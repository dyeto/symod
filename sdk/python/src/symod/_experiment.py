"""run_experiment(): one pass of a dataset through the user's task, scored."""

from __future__ import annotations

import asyncio
import hashlib
import inspect
import json
import logging
import math
import time
import uuid
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass, field
from typing import Any, Awaitable, Callable, Iterable, Union
from urllib.parse import quote

from openinference.instrumentation import suppress_tracing
from opentelemetry import context as otel_context
from opentelemetry import trace
from opentelemetry.context import Context
from opentelemetry.trace import Status, StatusCode

from ._register import config
from ._scores import put_experiment, score_body, send_scores

log = logging.getLogger("symod")

ATTR_ID = "symod.experiment.id"
ATTR_NAME = "symod.experiment.name"
ATTR_ITEM = "symod.experiment.item.id"

Scorer = Callable[..., Any]
"""Called with the keyword arguments it names among ``input``, ``output``,
``expected``, ``metadata`` and ``item``; returns a number, a boolean, a label,
a dict of score fields, a list of such dicts, or None (no score)."""

ExperimentScorer = Callable[[list["ItemResult"]], Any]
"""Called with the results of every item; returns the experiment's scores,
in the same forms as a scorer."""


@dataclass
class ItemResult:
    """One item of an experiment once run."""

    id: str
    item: dict[str, Any]
    output: Any = None
    #: The task's exception as "Type: message", None if it succeeded.
    error: str | None = None
    #: The item's scores by name: their fields (value, label, explanation, source).
    scores: dict[str, dict[str, Any]] = field(default_factory=dict)
    #: Scorers that raised, by name: "Type: message".
    scorer_errors: dict[str, str] = field(default_factory=dict)
    trace_id: str | None = None

    @property
    def input(self) -> Any:
        return self.item.get("input")

    @property
    def expected(self) -> Any:
        return self.item.get("expected")


@dataclass
class ExperimentResult:
    """What run_experiment() returns."""

    name: str
    #: The run's ID: each run_experiment() call is a new run.
    id: str
    items: list[ItemResult]
    #: The experiment's own scores (from experiment scorers), by name.
    scores: dict[str, dict[str, Any]]
    #: The experiment's page in Symod.
    url: str
    #: Set if sending the scores failed (the results above are still complete).
    send_error: str | None = None

    @property
    def errors(self) -> int:
        """Items whose task raised."""
        return sum(1 for r in self.items if r.error)

    def summary(self) -> dict[str, dict[str, Any]]:
        """Per item score name: count, then avg (numbers), true (share, for
        booleans) and labels (counts)."""
        out: dict[str, dict[str, Any]] = {}
        names = sorted({n for r in self.items for n in r.scores})
        for n in names:
            got = [r.scores[n] for r in self.items if n in r.scores]
            values = [s["value"] for s in got if "value" in s]
            row: dict[str, Any] = {"count": len(got)}
            if values and all(isinstance(v, bool) for v in values):
                row["true"] = sum(values) / len(values)
            elif values:
                row["avg"] = sum(values) / len(values)
            labels = Counter(s["label"] for s in got if "label" in s)
            if labels:
                row["labels"] = dict(labels.most_common())
            out[n] = row
        return out

    def __str__(self) -> str:
        lines = [f"Experiment {self.name}: {len(self.items)} items, {self.errors} errors"]
        for n, row in self.summary().items():
            parts = [f"{row['count']} scored"]
            if "avg" in row:
                parts.append(f"avg {row['avg']:.3g}")
            if "true" in row:
                parts.append(f"{row['true']:.0%} true")
            if "labels" in row:
                parts.append(" ".join(f"{k} {v}" for k, v in list(row["labels"].items())[:5]))
            lines.append(f"  {n}: " + ", ".join(parts))
        for n, s in self.scores.items():
            lines.append(f"  {n} (experiment): " + " ".join(str(s[k]) for k in ("value", "label") if k in s))
        if self.send_error:
            lines.append(f"  Scores not sent: {self.send_error}")
        lines.append(f"  {self.url}")
        return "\n".join(lines)

    def _repr_pretty_(self, p: Any, cycle: bool) -> None:  # IPython, Jupyter
        p.text(str(self))


def run_experiment(
    name: str,
    data: Iterable[Any],
    task: Callable[[dict[str, Any]], Any],
    scorers: Iterable[Scorer] = (),
    experiment_scorers: Iterable[ExperimentScorer] = (),
    max_concurrency: int = 4,
    metadata: dict[str, Any] | None = None,
) -> ExperimentResult:
    """Runs ``task`` on each item of ``data`` and scores it.

    ``data`` is a list of dicts with ``input`` and, optionally, ``id``,
    ``expected`` and ``metadata`` (anything else is not an item dict: it is
    used as the input). An item's ID is its ``id``, else a hash of its input:
    keep it the same from one experiment to the next, the comparison matches
    items by ID.

    Each call is a new run with its own ID, under ``name``: running the same
    name again keeps both runs, to compare them. ``metadata`` (a dict: the
    model, the prompt version...) is stored once with the run.

    Each item gets its own trace, whose root span carries the run's ID and
    name and the item ID; the task runs inside it, so instrumented calls nest
    under it. ``task`` gets the item dict. Then each scorer runs (not traced)
    and its scores go on the item's trace; an item whose task raised is not
    scored. A raising task or scorer marks the item's span as an error, and
    the experiment goes on. After the items, each experiment scorer gets the
    list of results and returns the experiment's own scores (an F1, a pass
    rate). Functions may be async.

    Works in a script and in Jupyter (there it runs in a thread). In async
    code, ``await arun_experiment(...)``.
    """
    coro = arun_experiment(name, data, task, scorers, experiment_scorers, max_concurrency, metadata)
    try:
        asyncio.get_running_loop()
    except RuntimeError:
        return asyncio.run(coro)
    with ThreadPoolExecutor(1) as pool:  # a loop is running (Jupyter): run in another thread
        return pool.submit(asyncio.run, coro).result()


async def arun_experiment(
    name: str,
    data: Iterable[Any],
    task: Callable[[dict[str, Any]], Any],
    scorers: Iterable[Scorer] = (),
    experiment_scorers: Iterable[ExperimentScorer] = (),
    max_concurrency: int = 4,
    metadata: dict[str, Any] | None = None,
) -> ExperimentResult:
    """run_experiment() for async code."""
    name = name.strip()
    if not name or len(name) > 200:
        raise ValueError("the experiment name must have 1 to 200 characters")
    if max_concurrency < 1:
        raise ValueError("max_concurrency must be at least 1")
    if metadata is not None and not isinstance(metadata, dict):
        raise ValueError("metadata must be a dict")
    cfg = config()
    tracer = cfg.provider.get_tracer("symod")
    items = [_as_item(d) for d in data]
    ids = [_item_id(it) for it in items]
    dup = [i for i, n in Counter(ids).items() if n > 1]
    if dup:
        raise ValueError(f"item IDs must be unique: {', '.join(dup[:5])} appear more than once")
    scorers = [(_scorer_name(s), s) for s in scorers]
    experiment_scorers = [(_scorer_name(s), s) for s in experiment_scorers]

    run_id = uuid.uuid4().hex
    run: dict[str, Any] = {"name": name}
    service = cfg.provider.resource.attributes.get("service.name")
    if isinstance(service, str) and service:
        run["service"] = service
    if metadata:
        run["metadata"] = metadata
    try:  # the spans create the run anyway, without its metadata
        await asyncio.to_thread(put_experiment, run_id, run)
    except Exception as e:
        log.warning("symod: experiment %s not announced: %s", name, e)

    sem = asyncio.Semaphore(max_concurrency)

    async def one(item_id: str, item: dict[str, Any]) -> ItemResult:
        async with sem:
            return await _run_item(tracer, run_id, name, item_id, item, task, scorers)

    results = list(await asyncio.gather(*(one(i, it) for i, it in zip(ids, items))))

    exp_scores: dict[str, dict[str, Any]] = {}
    for sname, fn in experiment_scorers:
        try:
            with suppress_tracing():
                got = await _call(fn, results)
            for s in _normalize(sname, got):
                exp_scores[s.pop("name")] = s
        except Exception as e:
            log.warning("symod: experiment scorer %s failed: %s: %s", sname, type(e).__name__, e)

    send_error = None
    bodies = [
        score_body(n, trace_id=r.trace_id, **s) for r in results if r.trace_id for n, s in r.scores.items()
    ] + [score_body(n, experiment_id=run_id, **s) for n, s in exp_scores.items()]
    if bodies:
        try:
            await asyncio.to_thread(send_scores, bodies)
        except Exception as e:
            send_error = str(e)
            log.error("symod: scores of %s not sent: %s", name, e)
    await asyncio.to_thread(cfg.provider.force_flush)
    try:  # after the flush, so the run ends once its spans are sent
        await asyncio.to_thread(put_experiment, run_id, {"name": name, "ended": True})
    except Exception as e:
        log.warning("symod: experiment %s not marked ended: %s", name, e)
    url = f"{cfg.base_url}/experiments/{quote(run_id, safe='')}"
    return ExperimentResult(name=name, id=run_id, items=results, scores=exp_scores, url=url, send_error=send_error)


async def _run_item(
    tracer: trace.Tracer,
    run_id: str,
    experiment: str,
    item_id: str,
    item: dict[str, Any],
    task: Callable[..., Any],
    scorers: list[tuple[str, Scorer]],
) -> ItemResult:
    res = ItemResult(id=item_id, item=item)
    # A new trace per item, even when called inside another span.
    span = tracer.start_span(
        f"{experiment} · {item_id}",
        context=Context(),
        attributes={
            ATTR_ID: run_id,
            ATTR_NAME: experiment,
            ATTR_ITEM: item_id,
            "openinference.span.kind": "CHAIN",
            **_value_attrs("input", item.get("input")),
        },
    )
    res.trace_id = format(span.get_span_context().trace_id, "032x")
    failures: list[str] = []
    token = otel_context.attach(trace.set_span_in_context(span))
    try:
        res.output = await _call(task, item)
        for k, v in _value_attrs("output", res.output).items():
            span.set_attribute(k, v)
    except Exception as e:
        res.error = f"{type(e).__name__}: {e}"
        span.record_exception(e)
        failures.append(res.error)
    finally:
        otel_context.detach(token)
    # The span ends when the task does: scoring time is not the item's latency.
    end_ns = time.time_ns()

    if res.error is None:
        kwargs = {
            "input": item.get("input"),
            "output": res.output,
            "expected": item.get("expected"),
            "metadata": item.get("metadata"),
            "item": item,
        }
        for sname, fn in scorers:
            try:
                with suppress_tracing():  # a judge's LLM calls stay out of the trace
                    got = await _call_kw(fn, kwargs)
                for s in _normalize(sname, got):
                    res.scores[s.pop("name")] = s
            except Exception as e:
                msg = f"{type(e).__name__}: {e}"
                res.scorer_errors[sname] = msg
                span.record_exception(e, attributes={"symod.scorer": sname})
                failures.append(f"scorer {sname}: {msg}")
                log.warning("symod: scorer %s failed on item %s: %s", sname, item_id, msg)

    span.set_status(Status(StatusCode.ERROR, failures[0]) if failures else Status(StatusCode.OK))
    span.end(end_time=end_ns)
    return res


def _as_item(d: Any) -> dict[str, Any]:
    if isinstance(d, dict) and "input" in d:
        return d
    return {"input": d}


def _item_id(item: dict[str, Any]) -> str:
    if item.get("id") is not None:
        item_id = str(item["id"]).strip()
        if not item_id or len(item_id) > 200:
            raise ValueError(f"item ID {item['id']!r} must have 1 to 200 characters")
        return item_id
    # Stable across experiments: the dataset's own input, canonical JSON.
    text = json.dumps(item.get("input"), sort_keys=True, default=str, ensure_ascii=False)
    return hashlib.sha256(text.encode()).hexdigest()[:16]


def _value_attrs(prefix: str, v: Any) -> dict[str, str]:
    """OpenInference input/output attributes: text as is, anything else as JSON."""
    if v is None:
        return {}
    if isinstance(v, str):
        return {f"{prefix}.value": v}
    try:
        return {f"{prefix}.value": json.dumps(v, default=str, ensure_ascii=False), f"{prefix}.mime_type": "application/json"}
    except (TypeError, ValueError):
        return {f"{prefix}.value": str(v)}


def _scorer_name(fn: Any) -> str:
    n = getattr(fn, "name", None) or getattr(fn, "__name__", None)
    if not isinstance(n, str) or not n or n == "<lambda>":
        raise ValueError(f"name the scorer {fn!r}: use a def, or set its name attribute")
    return n


async def _call(fn: Callable[..., Any], *args: Any) -> Any:
    """Calls fn; a sync function runs in a thread, with the current context."""
    if inspect.iscoroutinefunction(fn):
        return await fn(*args)
    out = await asyncio.to_thread(fn, *args)
    if inspect.isawaitable(out):
        out = await out
    return out


async def _call_kw(fn: Callable[..., Any], available: dict[str, Any]) -> Any:
    """Calls a scorer with the keyword arguments it names (all with **kwargs)."""
    params = inspect.signature(fn).parameters.values()
    if any(p.kind is inspect.Parameter.VAR_KEYWORD for p in params):
        kwargs = available
    else:
        kwargs = {p.name: available[p.name] for p in params if p.name in available}
        missing = [
            p.name
            for p in params
            if p.name not in available
            and p.default is inspect.Parameter.empty
            and p.kind not in (inspect.Parameter.VAR_POSITIONAL,)
        ]
        if missing:
            raise TypeError(f"scorer arguments must be among {', '.join(available)}; got {', '.join(missing)}")
    if inspect.iscoroutinefunction(fn):
        return await fn(**kwargs)
    out = await asyncio.to_thread(lambda: fn(**kwargs))
    if inspect.isawaitable(out):
        out = await out
    return out


ScoreReturn = Union[None, bool, int, float, str, dict, list]


def _normalize(name: str, got: ScoreReturn) -> list[dict[str, Any]]:
    """A scorer's return value as score dicts with a name."""
    if got is None:
        return []
    if isinstance(got, list):
        out = []
        for g in got:
            if not isinstance(g, dict) or "name" not in g:
                raise TypeError(f"scorer {name}: a list must hold dicts with a name")
            out += _normalize(g["name"], g)
        return out
    if isinstance(got, bool):
        return [{"name": name, "value": got}]
    if isinstance(got, (int, float)):
        if not math.isfinite(got):
            raise ValueError(f"scorer {name} returned {got}")
        return [{"name": name, "value": float(got) if isinstance(got, float) else got}]
    if isinstance(got, str):
        return [{"name": name, "label": got}]
    if isinstance(got, dict):
        allowed = {"name", "value", "label", "explanation", "source"}
        extra = set(got) - allowed
        if extra:
            raise TypeError(f"scorer {name}: unknown score fields {', '.join(sorted(extra))}")
        s = {k: v for k, v in got.items() if v is not None}
        s["name"] = got.get("name") or name
        if "value" not in s and "label" not in s:
            return []
        return [s]
    raise TypeError(f"scorer {name} returned a {type(got).__name__}: return a number, a boolean, a label or a dict")
