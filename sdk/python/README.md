# symod

The Python SDK of [Symod](https://github.com/dyeto/symod), a self-hosted monitor for LLM and tool calls. It does three things, each also possible with plain OpenTelemetry and Symod's HTTP API:

- `register()`: send your app's traces to Symod (OpenTelemetry + OpenInference, set up in one call);
- `score()`: attach a score to a trace (user feedback, a check);
- `run_experiment()`: run a dataset through your agent, score each answer, and compare runs in Symod.

Python 3.10 or later.

```sh
pip install "symod[langchain]"   # or symod[openai], symod[anthropic], or plain symod
```


## Send traces

```python
import symod

symod.register(base_url="http://localhost:8338", api_key="smd_...", project="travel-agent")
```

- `base_url` is the URL of the Symod server, the one of its UI. Spans go over OTLP/HTTP to `<base_url>/v1/traces`, with the API key when Symod has auth on. A trailing `/v1/traces`, `/v1/scores` or `/v1` (a Phoenix-style exporter URL) is dropped with a warning.
- `project` is the trace's project in Symod (OpenTelemetry's `service.name`).
- Turns on every OpenInference instrumentation installed (LangChain, OpenAI, Anthropic...): their calls are traced without more code. `auto_instrument=False` to skip it.
- LangChain's instrumentation does not trace embedding calls: add the provider's (`symod[langchain,openai]`) to see them, with their tokens and cost. A chat call then shows twice, LangChain's span and the provider's inside it; Symod counts it once.
- Arguments left out come from `SYMOD_BASE_URL`, `SYMOD_API_KEY`, `SYMOD_PROJECT`. The URL defaults to `http://localhost:8338`.
- Spans are sent in batches in the background; `symod.flush()` sends what is left (a script that ends right away). `batch=False` sends each span as it ends.
- Call it again (a notebook cell run twice) to change the URL, key or project: spans started afterwards follow.

## Scores

```python
# Inside a traced call: keep the trace's ID to score it later.
trace_id = symod.current_trace_id()

# Later, when the user answers:
symod.score("user_feedback", value=False, source="human", trace_id=trace_id)
```

- `value` is a number or a boolean, `label` a short text (`"pass"`, `"off_topic"`): one or both. `explanation` is optional.
- The target is `trace_id` (with `span_id` for one span), `experiment_id` (a run's `result.id`) or `session_id`. Without one, the trace being recorded.
- `source` is `"code"` (default), `"human"` or `"llm"`.
- The same name on the same target replaces the score. A name holds numbers or booleans, set by its first value.
- Errors from Symod raise `symod.SymodError` with its message.

## Experiments

An experiment is one pass of a dataset through your agent. Each `run_experiment()` call is a new run with its own ID: running the same name again keeps both runs, so you can compare them. Symod shows each item's answer, scores, latency and cost, and compares two runs item by item.

```python
import symod

symod.register(project="travel-agent")

questions = [
    {"id": "q1", "input": "Best time to visit Kyoto?", "expected": "spring or autumn"},
    {"id": "q2", "input": "Do I need a visa for Japan?", "expected": "depends on the passport"},
]

def answer(item):
    return agent.invoke(item["input"])

def mentions_expected(output, expected):
    return expected.lower() in output.lower()

def pass_rate(results):
    scored = [r for r in results if "mentions_expected" in r.scores]
    return sum(r.scores["mentions_expected"]["value"] for r in scored) / len(results)

result = symod.run_experiment(
    "prompt-v2-2026-12-18",
    data=questions,
    task=answer,
    scorers=[mentions_expected],
    experiment_scorers=[pass_rate],
)
print(result)        # items, errors, each score, and the link to the experiment
```

- **Items**: dicts with `input` and, optionally, `id`, `expected` and `metadata`. Anything else is taken as the input. The ID is `id`, else a hash of the input: keep it the same in every experiment, the comparison matches items by ID.
- **Task**: gets the item dict and returns the output. It runs inside the item's trace, so instrumented calls (LLM, tools) appear under it.
- **Scorers**: functions that name the arguments they need among `input`, `output`, `expected`, `metadata` and `item`. They return a number, a boolean, a label, a dict (`value`, `label`, `explanation`, `source`, and `name` to rename), a list of such dicts with names, or `None`. The score's name is the function's name. Scorers are not traced: an LLM judge's calls do not count in the item's cost or latency.
- **Experiment scorers**: get the list of `ItemResult` (`id`, `item`, `output`, `error`, `scores`) and return the experiment's own scores, for a metric that is not an average of item scores (F1, a pass rate).
- **Failures**: an exception in the task or a scorer marks the item's trace as failed, and the experiment goes on. A failed task is not scored.
- `max_concurrency` (default 4) items run at once. Functions may be async. In Jupyter it works as is; in async code, `await symod.arun_experiment(...)`.
- `metadata` (a dict: the model, the prompt version...) is stored once with the run and shown on its page. Nothing else is collected.
- Returns an `ExperimentResult`: `id` (the run's), `name`, `items`, `scores` (the experiment's), `errors`, `summary()`, `url`.

Without the SDK, the same with plain OpenTelemetry: set `symod.experiment.id` (one per run), `symod.experiment.name` and `symod.experiment.item.id` on each item's root span, and send scores to `POST /v1/scores` (see Symod's README).

SDK 0.2 needs a Symod server with experiment runs (`symod.experiment.id`); older servers do not support it.

## Develop

```sh
cd sdk/python
uv venv && uv pip install -e ".[test,langchain]" langchain-core
pytest   # builds symod from this repository (needs Go), or set SYMOD_BIN
```

Released with a tag `py-vX.Y.Z` matching the version in `pyproject.toml`.
