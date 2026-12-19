from __future__ import annotations

import asyncio
import urllib.parse

import pytest
from opentelemetry import trace

import symod
from symod import SymodError


def exp_path(name: str) -> str:
    return "/api/experiments/" + urllib.parse.quote(name, safe="/")


def test_register_sends_traces_with_the_key(auth_server):
    provider = symod.register(base_url=auth_server.url + "/", api_key=auth_server.api_key, project="sdk-auth", batch=False)
    with provider.get_tracer("t").start_as_current_span("hello") as span:
        trace_id = symod.current_trace_id()
        assert trace_id == format(span.get_span_context().trace_id, "032x")
        symod.score("checked", value=True)
    got = auth_server.wait(f"/api/traces/{trace_id}", lambda r: r["trace"]["service"] == "sdk-auth")
    assert got["scores"][0]["name"] == "checked" and got["scores"][0]["value"] is True

    symod.register(base_url=auth_server.url, api_key="smd_wrong", auto_instrument=False)
    with pytest.raises(SymodError, match="401|API key"):
        symod.score("checked", value=False, trace_id=trace_id)


def test_register_reads_the_environment(server, monkeypatch):
    monkeypatch.setenv("SYMOD_BASE_URL", server.url)
    monkeypatch.setenv("SYMOD_PROJECT", "from-env")
    provider = symod.register(auto_instrument=False)
    with provider.get_tracer("t").start_as_current_span("env") as span:
        trace_id = format(span.get_span_context().trace_id, "032x")
    symod.flush()
    server.wait(f"/api/traces/{trace_id}", lambda r: r["trace"]["service"] == "from-env")


def test_score_targets(server):
    symod.register(base_url=server.url, project="sdk", auto_instrument=False)
    with pytest.raises(ValueError, match="no trace"):
        symod.score("x", value=1)
    with pytest.raises(ValueError, match="value or a label"):
        symod.score("x", trace_id="a" * 32)
    symod.score("note", label="later", explanation="sent after the trace", source="human", trace_id="b" * 32)
    symod.score("f1", value=0.5, experiment="some-experiment")
    with pytest.raises(SymodError, match="boolean"):
        symod.score("note", value=True, trace_id="b" * 32, span_id="c" * 16)
        symod.score("note", value=1, trace_id="b" * 32)


QUESTIONS = [
    {"id": "q1", "input": "2+2", "expected": "4"},
    {"id": "q2", "input": "3+3", "expected": "6"},
    {"id": "q3", "input": "10/0", "expected": "error"},
    {"id": "q4", "input": "5*5", "expected": "25", "metadata": {"level": "easy"}},
]


def calc(item):
    a = item["input"]
    with trace.get_tracer("app").start_as_current_span("eval"):  # nested under the item span
        return str(int(eval(a)))  # q3 raises ZeroDivisionError


def exact(output, expected):
    return output == expected


def length(output):
    return len(output)


def verdict(output, expected):
    return {"label": "pass" if output == expected else "fail", "explanation": f"expected {expected}"}


def fragile(item, output):
    if item["id"] == "q2":
        raise RuntimeError("judge unavailable")
    return 1


def accuracy(results):
    scored = [r for r in results if "exact" in r.scores]
    return {"value": sum(r.scores["exact"]["value"] for r in scored) / len(results), "explanation": f"{len(scored)} scored"}


def test_run_experiment(server):
    symod.register(base_url=server.url, project="calc", auto_instrument=False)
    res = symod.run_experiment(
        "calc-v1",
        data=QUESTIONS,
        task=calc,
        scorers=[exact, length, verdict, fragile],
        experiment_scorers=[accuracy],
        max_concurrency=2,
        metadata={"prompt": "v1"},
    )
    by_id = {r.id: r for r in res.items}
    assert [r.id for r in res.items] == ["q1", "q2", "q3", "q4"]
    assert by_id["q3"].error.startswith("ZeroDivisionError") and by_id["q3"].scores == {}
    assert by_id["q1"].scores["exact"] == {"value": True} and by_id["q1"].scores["length"] == {"value": 1}
    assert by_id["q1"].scores["verdict"] == {"label": "pass", "explanation": "expected 4"}
    assert "fragile" not in by_id["q2"].scores and "judge unavailable" in by_id["q2"].scorer_errors["fragile"]
    assert res.errors == 1 and res.send_error is None
    assert res.scores["accuracy"]["value"] == 0.75
    assert res.summary()["exact"] == {"count": 3, "true": 1.0}
    assert res.url == server.url + "/experiments/calc-v1"
    assert "calc-v1: 4 items, 1 errors" in str(res)

    d = server.wait(exp_path("calc-v1"), lambda d: d["experiment"]["traces"] == 4 and d["experiment"]["errors"] == 2)
    e = d["experiment"]
    assert e["service"] == "calc" and e["items"] == 4
    assert e["scores"][0]["name"] == "accuracy" and e["scores"][0]["explanation"] == "3 scored"
    items = {it["item"]: it for it in d["items"]}
    assert items["q1"]["input"] == "2+2" and items["q1"]["output"] == "4"
    assert items["q1"]["trace"]["span_count"] == 2  # the task's span is in the item's trace
    assert {s["name"] for s in items["q1"]["scores"]} == {"exact", "length", "verdict", "fragile"}
    assert items["q3"]["trace"]["status"] == "error" and items["q3"]["scores"] == []
    assert items["q2"]["trace"]["status"] == "error"  # its scorer raised

    t = server.get(f"/api/traces/{by_id['q4'].trace_id}")
    root = next(s for s in t["spans"] if not s.get("parent_id"))
    assert root["payload"]["attributes"]["metadata"] == '{"prompt": "v1"}'
    assert root["experiment"] == "calc-v1" and root["item"] == "q4"


def test_hashed_ids_are_stable(server):
    symod.register(base_url=server.url, project="calc", auto_instrument=False)
    data = [{"input": {"a": 1, "b": 2}}, {"input": {"b": 3, "a": 4}}, "plain text input"]

    async def add(item):  # async tasks too
        await asyncio.sleep(0.01)
        x = item["input"]
        return x["a"] + x["b"] if isinstance(x, dict) else x

    a = symod.run_experiment("hash-a", data, add, scorers=[length_or_value])
    b = symod.run_experiment("hash-b", list(reversed(data)), add, scorers=[length_or_value])
    assert sorted(r.id for r in a.items) == sorted(r.id for r in b.items)
    assert all(len(r.id) == 16 for r in a.items)
    c = server.wait(
        "/api/experiments/compare?a=hash-a&b=hash-b",
        lambda c: len(c["items"]) == 3,
    )
    assert c["only_a"] == [] and c["only_b"] == []


async def length_or_value(output):
    return output if isinstance(output, int) else len(output)


def test_inside_a_running_loop(server):
    """As in Jupyter: the sync call works while an event loop runs."""
    symod.register(base_url=server.url, project="calc", auto_instrument=False)

    async def notebook_cell():
        return symod.run_experiment("in-loop", [{"id": 1, "input": "x"}], lambda item: item["input"])

    res = asyncio.run(notebook_cell())
    assert res.items[0].output == "x" and res.items[0].id == "1"


def test_bad_arguments(server):
    symod.register(base_url=server.url, auto_instrument=False)
    with pytest.raises(ValueError, match="unique"):
        symod.run_experiment("dup", [{"id": 1, "input": 1}, {"id": "1", "input": 2}], str)
    with pytest.raises(ValueError, match="name the scorer"):
        symod.run_experiment("lam", [1], str, scorers=[lambda output: 1])
    res = symod.run_experiment("bad-scorer", [{"id": "a", "input": 1}], str, scorers=[wrong_args])
    assert "scorer arguments" in res.items[0].scorer_errors["wrong_args"]


def wrong_args(answer):
    return 1


def test_langchain_is_traced_under_the_item(server):
    pytest.importorskip("openinference.instrumentation.langchain")
    from langchain_core.language_models.fake_chat_models import FakeListChatModel

    symod.register(base_url=server.url, project="lc")
    model = FakeListChatModel(responses=["Paris", "Rome"])

    def ask(item):
        return model.invoke(item["input"]).content

    def judge(output):  # its LLM call is not traced
        return model.invoke("judge " + output).content == "Rome"

    res = symod.run_experiment("lc-v1", [{"id": "fr", "input": "Capital of France?"}], ask, scorers=[judge])
    assert res.items[0].output == "Paris" and res.items[0].scores["judge"] == {"value": True}
    d = server.wait(exp_path("lc-v1"), lambda d: d["items"] and d["items"][0]["trace"]["llm_count"] == 1)
    assert d["items"][0]["trace"]["span_count"] == 2  # the item span and the model call, no judge


def test_base_url_api_suffix(server):
    with pytest.warns(UserWarning, match="ends with /v1/traces: using"):
        symod.register(base_url=server.url + "/v1/traces/", project="suffix", auto_instrument=False)
    assert symod._register.config().base_url == server.url
    # A path prefix (a reverse proxy) is kept.
    symod.register(base_url="http://proxy.example/symod/", auto_instrument=False)
    assert symod._register.config().base_url == "http://proxy.example/symod"
