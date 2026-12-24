"""score(): POST /v1/scores."""

from __future__ import annotations

import json
import urllib.error
import urllib.parse
import urllib.request
from typing import Any

from opentelemetry import trace

from ._register import config

SOURCES = ("code", "human", "llm")


class SymodError(Exception):
    """Symod refused a request: the message is the server's."""


def current_trace_id() -> str | None:
    """The ID of the trace being recorded, to keep and score later (user feedback)."""
    ctx = trace.get_current_span().get_span_context()
    return format(ctx.trace_id, "032x") if ctx.is_valid else None


def _current_span_ids() -> tuple[str, str] | None:
    ctx = trace.get_current_span().get_span_context()
    return (format(ctx.trace_id, "032x"), format(ctx.span_id, "016x")) if ctx.is_valid else None


def score(
    name: str,
    value: float | bool | None = None,
    label: str | None = None,
    explanation: str | None = None,
    source: str = "code",
    trace_id: str | None = None,
    span_id: str | None = None,
    experiment_id: str | None = None,
    session_id: str | None = None,
) -> None:
    """Sends one score.

    The target is ``trace_id`` (with ``span_id`` for one span),
    ``experiment_id`` (a run's ``ExperimentResult.id``) or ``session_id``;
    without one, the trace being recorded. Give a
    ``value`` (a number or a boolean), a ``label``, or both. Sending the same
    name on the same target again replaces the score.
    """
    if trace_id is None and span_id is None and experiment_id is None and session_id is None:
        trace_id = current_trace_id()
        if trace_id is None:
            raise ValueError("no trace is being recorded: give trace_id, experiment_id or session_id")
    send_scores([score_body(name, value, label, explanation, source, trace_id, span_id, experiment_id, session_id)])


def score_body(
    name: str,
    value: Any = None,
    label: str | None = None,
    explanation: str | None = None,
    source: str = "code",
    trace_id: str | None = None,
    span_id: str | None = None,
    experiment_id: str | None = None,
    session_id: str | None = None,
) -> dict[str, Any]:
    if source not in SOURCES:
        raise ValueError(f"source must be one of {', '.join(SOURCES)}")
    if value is None and label is None:
        raise ValueError(f"score {name!r} needs a value or a label")
    body: dict[str, Any] = {"name": name, "source": source}
    for k, v in (
        ("trace_id", trace_id),
        ("span_id", span_id),
        ("experiment_id", experiment_id),
        ("session_id", session_id),
        ("value", value),
        ("label", label),
        ("explanation", explanation),
    ):
        if v is not None:
            body[k] = v
    return body


BATCH = 1000  # the most POST /v1/scores takes at once


def _headers() -> dict[str, str]:
    headers = {"Content-Type": "application/json"}
    key = config().api_key
    if key:
        headers["Authorization"] = f"Bearer {key}"
    return headers


def put_experiment(experiment_id: str, body: dict[str, Any], timeout: float = 30) -> None:
    """Creates or updates an experiment run: PUT /v1/experiments/{id}."""
    cfg = config()
    url = f"{cfg.base_url}/v1/experiments/{urllib.parse.quote(experiment_id, safe='')}"
    req = urllib.request.Request(url, data=json.dumps(body, default=str).encode(), headers=_headers(), method="PUT")
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            resp.read()
    except urllib.error.HTTPError as e:
        try:
            msg = json.loads(e.read()).get("error", e.code)
        except Exception:
            msg = f"HTTP {e.code}"
        raise SymodError(f"PUT /v1/experiments: {msg}") from None


def send_scores(scores: list[dict[str, Any]], timeout: float = 30) -> None:
    """Sends scores in batches. Each batch is stored whole or refused whole."""
    cfg = config()
    headers = _headers()
    for i in range(0, len(scores), BATCH):
        part = scores[i : i + BATCH]
        body = json.dumps(part[0] if len(part) == 1 else {"scores": part}).encode()
        req = urllib.request.Request(f"{cfg.base_url}/v1/scores", data=body, headers=headers, method="POST")
        try:
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                resp.read()
        except urllib.error.HTTPError as e:
            raise SymodError(_message(e, part)) from None


def _message(e: urllib.error.HTTPError, part: list[dict[str, Any]]) -> str:
    try:
        data = json.loads(e.read())
    except Exception:
        return f"POST /v1/scores: HTTP {e.code}"
    msg = f"POST /v1/scores: {data.get('error', e.code)}"
    if isinstance(data.get("index"), int) and data["index"] < len(part):
        msg += f" (score {part[data['index']].get('name')!r})"
    return msg
