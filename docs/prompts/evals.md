# Prompt: add scores and experiments to Symod

> Status: ready. The study of existing tools is at the end; each choice below says whether it follows the usual practice or is Symod's own.

You are working on Symod, a lightweight, self-hosted monitoring tool for LLM and tool calls (Go backend, React UI embedded in one binary, SQLite). Read `CONTEXT.md`, `ARCHI.md` and `DESIGN.md` first. Add **scores** (marks attached to traces, sent by the user's code) and **experiments** (the traces of one pass of a dataset through the agent, and the comparison of two experiments). Keep Symod light: no new service, the server stays one binary with SQLite. A new Go or npm dependency only if it saves real work, named and justified in the summary of the work. The Python SDK is a separate package with its own dependencies.

## Goals

1. Let the user's code attach scores to traces: user feedback, its own checks, the results of a test script, an LLM judge it runs itself.
2. Show scores where traces are read: on the trace, as a filter of the trace list, and on a Scores page with their trend.
3. Group the traces of an experiment and compare two experiments item by item: scores, cost, latency, errors.

The server stores no datasets and runs nothing. A small Python SDK (`sdk/python/`, optional) runs the dataset through the user's agent and sends the scores, as every tool studied does from its SDK; the dataset stays in the user's code (Langfuse also accepts local data). Everything the SDK does is also possible with plain OpenTelemetry and the HTTP API, documented as the base.

## Concepts

- **Score**: a named mark on exactly one target (as Langfuse, whose score has exactly one of traceId, observationId, sessionId, datasetRunId):
  - a **trace**, or one **span** of a trace: one answer;
  - an **experiment**: the whole dataset, for a metric that is not an average of item scores (precision, recall, F1, pass rate against a threshold), computed by the user's code (Langfuse: run evaluators). Symod cannot compute these itself;
  - a **session**: one conversation. Designed now (table and API accept it), shown in a later work.

  With:
  - `value`: a number (`4.5`) or a boolean (`true`), optional;
  - `label`: a short text category (`"pass"`, `"hors_sujet"`), optional;
  - at least one of the two, both allowed (as Phoenix, LangSmith and OpenTelemetry: `value: 0.2, label: "fail"`);
  - `explanation`: optional text (OpenTelemetry's name; Phoenix "explanation", MLflow "rationale", Langfuse/LangSmith "comment");
  - `source`: `code` (default), `human` or `llm`, sent by the client (all tools have it: Phoenix annotator_kind, MLflow source_type, LangSmith feedback_source).
- **Statistics**: each filled field is summarized on its own, so no type has to be declared. Numbers: average. Booleans: share of `true`. Labels: distribution. A name with both shows both (`faithfulness avg 0.71 · pass 82% fail 18%`).
- **Number or boolean**: the only kind to keep apart, given by the JSON type (`true`/`false` against a number). The first score stored under a name with a `value` sets it for that name, for the whole instance (not per project: a score can arrive before its trace, so its project is not known yet). A `value` of the other kind under that name is refused. Free again once no score of that name has a `value`. Labels need no kind.
- **Direction**: per score name, "higher is better" (default, as LangSmith), "lower is better", or "none" (as Phoenix's maximize / minimize / none). Set on the Scores page. Used to count and color improvements and regressions when comparing experiments. Labels have no direction.
- **Experiment**: the traces of one pass of a dataset through the agent, under one name. **Item**: one entry of the dataset (Langfuse's word; LangSmith and Phoenix say "example", MLflow "record"). One trace per item, whose root span carries the attributes `symod.experiment.name` and `symod.experiment.item.id` (as Langfuse's `langfuse.experiment.name` and `langfuse.experiment.item.id` on the root span of each item trace, with no span enclosing the whole experiment). The SDK sets them; without it, set them on the root span. Item IDs must be stable across experiments.
- An item can have several traces in an experiment (a retry): the most recent one counts for the item, all of them count for the experiment's cost and errors.

## Sending scores

- `POST /v1/scores`. Under `/v1/`, so it already takes the API key when auth is on, like `/v1/traces` (no change to `internal/auth`). This follows the usual practice: every tool studied sends scores through a dedicated API, not inside the traces (only OpenTelemetry's draft event does).
- No CORS on this route: a browser page would need the API key in its code, readable by any visitor, and that key also accepts traces. Feedback from a browser goes through the app's back end. Signed, limited tokens for browsers (as LangSmith's presigned feedback tokens) come later.
- Body, JSON only: one score, or a batch `{"scores": [...]}` (up to 1000):

  ```json
  {"trace_id": "4bf92f3577b34da6a3ce929d0e0e4736", "span_id": "00f067aa0ba902b7",
   "name": "faithfulness", "value": 0.2, "label": "fail",
   "explanation": "Cites a hotel that is not in the search results", "source": "llm"}
  {"experiment": "prompt-v2-2026-12-18", "name": "f1", "value": 0.83}
  ```

- Fields:
  - The target, exactly one of:
    - `trace_id`: 32 hex characters, stored lowercase (the form OpenTelemetry gives: `format(span.get_span_context().trace_id, "032x")`), with optional `span_id` (16 hex characters; absent: the score is on the trace);
    - `experiment`: an experiment name (1–200 characters);
    - `session_id`: a session ID (1–200 characters).
  - `name`: required, 1–64 characters among letters, digits, `_`, `-`, `.`. Case-sensitive.
  - `value`: a finite number or a boolean. `label`: 1–100 characters. At least one.
  - `explanation`: optional, up to 2000 characters.
  - `source`: optional, `code` | `human` | `llm`, default `code`.
- The key is (target, `name`): sending it again **replaces** the score, `created_at` is kept and `updated_at` set (as Phoenix's default; MLflow keeps several instead, which is for several reviewers: later).
- The target does not have to exist yet: traces are written in batches, and a fast script can score before. The score is stored and appears with its trace, experiment or session. (Not stated by any tool studied.)
- Validation is all or nothing: one invalid score refuses the whole request with `400` and `{"error": "...", "index": n}`. Body up to 1 MB (`413` above).
- Response: `200` with `{"stored": n}`.
- `DELETE /v1/scores` with the key (target and `name`): deletes that score, `404` if absent.

## Storage

- Table `scores` (through the existing `schema` and `migrate` in `internal/store`): `scope` (`trace` | `span` | `experiment` | `session`, as Langfuse's four targets), `target` (the trace ID for `trace` and `span`, else the experiment name or session ID), `span_id` (`''` unless scope `span`), `name`, `value` (REAL, null if absent; 1/0 for booleans), `is_bool` (0/1), `label` (TEXT, `''` if absent), `explanation`, `source`, `created_at`, `updated_at`. Primary key (`scope`, `target`, `span_id`, `name`), `WITHOUT ROWID`. Indexes (`name`, `value`) and (`name`, `label`) for the filters.
- Table `score_names`: `name` primary key, `direction` (`higher` | `lower` | `none`). A row only when the user changes the default.
- Experiments: span columns `experiment` and `item` (migration, `DEFAULT ''`), filled at ingest from the two attributes (trimmed, cut to 200 characters), and the same two trace columns rebuilt in `refreshTrace` the way `session_id` is. Index `traces (experiment, start_ns) WHERE experiment != ''`.
- Scores are written directly in one transaction (`BEGIN IMMEDIATE`), not through the span writer: a request is small, and the kind check must not race with another first score of the same name.
- Symod deletes no trace today. When a retention policy is added, it must delete the scores of the traces it deletes, and those of experiments and sessions left without traces.

## Reading API (login session, under `/api`)

- `GET /api/traces/{id}`: add `scores` (trace and span scores).
- `GET /api/traces`: filter `score=<name>` with one condition: `lt`, `lte`, `gt`, `gte`, `eq` on the value; `eq=true|false` for booleans; `label=<text>`. A trace matches if any of its scores with that name (on the trace or one of its spans) meets it. `score=<name>` alone: traces that have it. Also `experiment=<name>`.
- `GET /api/scores?range=24h|7d|30d&tz=&service=`: one row per score name of trace and span scores (experiment scores live on the Experiments pages): direction, count, value summary and label summary (the 10 most frequent labels, then "other"), the same on the previous window, and a series in the dashboard's buckets. Window by the trace's start time, as the dashboard; scores whose trace has not arrived are left out.
- `PUT /api/scores/{name}/direction`.
- Experiments: list (most recent first: name, project, first and last start, traces, items, errors, cost, p50/p95 duration, the experiment's own scores, the summary of every item score), one experiment (totals, its own scores, one row per item with its latest trace and its scores, the traces without an item), and the comparison of two (totals and experiment scores side by side, one row per item present in both, items present in only one listed apart, improvements and regressions counted per score).
  Routes: `GET /api/experiments?service=&cursor=`, `GET /api/experiments/{name}`, `GET /api/experiments/compare?a=&b=` (later: `sort`, `reverse`, `limit`, `q`, `only_limit`; only the most different items are returned). Also `experiment=<name>` on `GET /api/traces`.

## UI

- Sidebar: "Evals (soon)" becomes a section titled **Evaluation** (small grey uppercase label, as in Langfuse's sidebar) with **Scores** and **Experiments**.
- **Trace page**: under the header numbers, a row of score chips: `correctness 4` · `has_sources ✓` · `faithfulness 0.2 fail`; the explanation and source on hover. Span scores in the span panel, above its tabs. Nothing when there are none.
- **Trace list**: the score filter as a removable chip next to the tool filter. Set from the Scores page and from a chip on the trace page. No new column.
- **Scores page** (`/scores`): range picker and project selector as on the dashboard. One row per score name: name, count, value summary, label summary, change against the previous window, direction (editable). Colored by direction (no color for "none"). A row opens the score: its series (average per bucket, share of `true`, or stacked label counts with up to 8 colors then "other"), the table view, and links to the trace list filtered on it. Empty state: how to send a score, Python example.
- **Experiments page** (`/experiments`): the table of experiments: name, project, items, started, duration, errors, cost, p95, then the experiment's own scores (`f1 0.83`), then one column per item score (average, share of `true`, or top label; horizontal scroll past a few). A row opens the experiment: totals, its own scores as chips (explanation on hover), and the item table. Tick two to **Compare**: totals and experiment scores side by side with the change (colored by direction), then one row per item with each score `a → b`, improvements green and regressions red by the score's direction (as LangSmith and Braintrust), neutral for "none" and labels; counts of improvements and regressions per score in the header; every column sorts; items present in only one experiment listed below. Latency, cost and errors are compared too (among the tools studied, only Braintrust does it; Symod already has them).
- Follow `DESIGN.md`; reuse the dashboard's `Card`, `BarChart`, one-line tables and range picker. Light and dark, same responsive rules as the dashboard.

## Python SDK (`sdk/python/`)

Package `symod` (free on PyPI, checked 2026-12-18), its own version and tags `py-vX.Y.Z` (the `v*` tags publish the Docker images). Depends on `opentelemetry-sdk`, `opentelemetry-exporter-otlp-proto-http` and `openinference-instrumentation`; each framework instrumentation is an extra (`symod[langchain]`, `symod[openai]`). Python 3.10+, the minimum of `opentelemetry-sdk` and the OpenInference instrumentations (checked on PyPI 2026-12-18; the LangChain extra needs 3.11 through `langchain-core`).

- `symod.register(base_url=None, api_key=None, project=None, auto_instrument=True, batch=True) -> TracerProvider`: sets an OTLP/HTTP exporter to `<base_url>/v1/traces` with `Authorization: Bearer <api_key>`, `service.name = project`, and turns on the installed OpenInference instrumentations. Reads `SYMOD_BASE_URL`, `SYMOD_API_KEY`, `SYMOD_PROJECT` when not given. Modeled on Phoenix's `phoenix.otel.register(endpoint, project_name, headers, batch, auto_instrument, api_key)`, which also reads its settings from environment variables and returns the tracer provider.
- `symod.score(name, value=None, label=None, explanation=None, source="code", trace_id=None, span_id=None, experiment=None, session_id=None)`: sends one score; without a target, the current trace. For feedback later, `symod.current_trace_id()` gives the ID to keep.
- `symod.run_experiment(name, data, task, scorers=(), experiment_scorers=(), max_concurrency=4, metadata=None)`:
  - `data`: a list of dicts; an item's ID is its `id` key, else a hash of its `input` computed by the SDK (stable because it is the dataset's own input, not what the framework builds from it).
  - For each item: opens the root span with the two attributes, calls `task(item)`, then each scorer with `input`, `output`, `expected` and `metadata`; a scorer returns a number, a boolean, a label, or a dict of score fields. Scores go in batches to `/v1/scores`.
  - Item scores go on the item's trace, never on a span. The Experiments pages count only trace scores; span scores sent through the API on those traces show on the trace page only.
  - After all items: each experiment scorer gets the list of results (item, output, its scores, error) and returns the experiment's scores (same return forms), sent with `experiment` as target (Langfuse: run evaluators, `item_results`).
  - An exception in `task` or a scorer marks that item's span as an error and moves on (Langfuse: "individual failures don't stop the experiment"). Async functions supported.
  - Flushes the exporter and returns a summary (per score, items, errors) and the link to the experiment page.
- Tests with `pytest` against a real Symod binary started by the test, run in CI.

## Python example for the docs and empty states

```python
import symod
symod.register(base_url="http://localhost:8338", api_key="smd_...", project="travel-agent")

symod.run_experiment("prompt-v2-2026-12-18", data=questions, task=lambda ex: agent.invoke(ex["input"]),
                     scorers=[has_sources, correctness], experiment_scorers=[f1])

symod.score("user_feedback", value=False, source="human", trace_id=saved_trace_id)
```

Without the SDK: the same with plain OpenTelemetry attributes and `POST /v1/scores` (`requests`), shown in the README. Check the examples against a real LangChain run before writing them in the docs.

## Not in this work (keep the design ready)

- Manual scores in the UI, LLM-as-a-judge evaluators run by Symod, built-in scorers in the SDK (deterministic experiment metrics such as accuracy, precision, recall, F1, then LLM judges; compare with Braintrust `autoevals`, MLflow and Weave first), annotation queues, datasets stored in Symod, a TypeScript SDK, several scores per name (several reviewers), signed browser tokens, showing session scores (on the Sessions pages and as a filter; the API already stores them, as Langfuse's `sessionId` target), scores on the dashboard, statistical tests between experiments (MLflow does them), reading OpenTelemetry's `gen_ai.evaluation.result` events once stable, OpenInference's feedback convention (scores as `evaluations.*` attributes on an EVALUATOR span).

## Tests

- `POST /v1/scores`: value number, boolean, label only, value and label, batch, replace on the same key, `created_at` kept, score before its trace then the trace arrives, every validation error and that nothing of an invalid batch is stored, `index`, body too large, number/boolean conflict, kind free again after deleting, `source` default and values, each target (trace, span, experiment, session) and that exactly one is required, `DELETE` and `404`, no CORS headers.
- Auth on: `401` without a key on `/v1/scores`, `200` with one; a key does not open `/api`. Auth off: open.
- Trace list filters: every operator, booleans, labels, span scores match the trace.
- `/api/scores`: summaries per field, previous window, project filter, scores without a trace left out, direction.
- Ingest: experiment and item from the root span attributes, trimmed and cut, on the trace when only an inner span has them, none when absent.
- Experiments API: totals, latest trace per item, traces without an item, items only in one experiment, retries counted in cost, improvements and regressions by direction.
- SDK: `register` sends to Symod with the key, `run_experiment` with IDs and with hashed inputs, experiment scorers, a failing task or scorer, `score` on the current trace and on a saved one.
- `make test`, and every page in the browser, light and dark, at 700, 1050, 1300 and 1900 px.

## Docs

- README: a "Scores and experiments" section after Sessions. ARCHI.md: tables, endpoints, retention must delete scores. DESIGN.md: the Evaluation section, the pages, the chips. CONTEXT.md: the decisions and that they follow the study below.

## Constraints

- Go 1.23.9 (`GOTOOLCHAIN=local`). A new Go or npm dependency only if it saves real work, named and justified in the summary of the work.
- Existing databases keep working (migrations); existing traces stay.
- Don't commit: leave the changes for review.

## Study of existing tools (2026-12-18, from their docs)

| | Score fields | Attached to | Same name sent again | Sent by | Example across experiments | Direction |
|---|---|---|---|---|---|---|
| Langfuse | value, data type (numeric, categorical, boolean, text), comment, source | trace, span, session, dataset run | not read | API / SDK | stored dataset item | not read |
| Phoenix | score + label + explanation, annotator_kind | span, trace, session, document | replaces, unless a different `identifier` | `POST /v1/span_annotations`, SDK | stored dataset example | maximize / minimize / none per config |
| LangSmith | score (number) + value (text), comment, source | run (trace or span) | not stated | `client.create_feedback`; presigned tokens for browsers | stored dataset example | per key, higher is better by default, red/green |
| Braintrust | score 0–1 | span | explicit merge | feedback API, `logger.log(scores=...)` | by input, or a chosen comparison key | regressions counted, red/green |
| MLflow | value (any type), rationale, source (human, LLM judge, code) | trace, optional span | several kept; override marks the old one invalid | `mlflow.log_feedback` | request tag, else hash of the inputs | statistical tests (p-value) |
| Weave | reaction, note, custom JSON | call | not stated | `call.feedback.add` (Python only) | not stated | not stated |
| OpenTelemetry `gen_ai.evaluation.result` (in development) | name, score.value, score.label, explanation | parent span (an event) | — | inside the trace | — | — |

Experiments everywhere are created by an SDK function that runs the dataset and links the traces; none relies on the user tagging traces by hand.

Second pass (2026-12-18):
- Langfuse without its SDK (experiments via OpenTelemetry): one trace per item, no span enclosing the experiment; the root span carries `langfuse.experiment.item.id` and the item's input and output; experiment-level attributes (`langfuse.experiment.id`, `.name`, `.dataset.id`, `.metadata.*`) are propagated to every span by OTel Baggage. Local data is supported; item IDs are the user's and must stay stable across runs. Scores attach to the root span. `run_experiment(name, run_name, description, data, task, evaluators, run_evaluators, max_concurrency, metadata)`; evaluators get `input`, `output`, `expected_output`, `metadata`; one failed item does not stop the run.
- Phoenix: `phoenix.otel.register(endpoint, project_name, headers, batch, auto_instrument, protocol, api_key)`, settings also from `PHOENIX_*` environment variables, returns the tracer provider; `auto_instrument` only turns on the `openinference-instrumentation-*` packages installed. How Phoenix links experiment traces: not stated.
- OpenInference spec (now in `spec/attributes/` and `spec/feedback/`): context attributes `session.id`, `user.id`, `metadata`, `tag.tags`, copied onto every span its instrumentations create while the context is active (`using_metadata` and `using_attributes` exist in `openinference-instrumentation`, checked locally). A feedback convention (`evaluations.*` / `annotations.*` attributes, post-hoc scores on an EVALUATOR span linked to the target). No experiment or dataset convention.

Not read: the compare views of Langfuse and Phoenix in detail; Phoenix's `run_experiment` internals.

Sources: langfuse.com/docs/evaluation (overview, core-concepts, scores/data-model, llm-as-a-judge, annotation-queues, experiments, experiments-via-sdk, experiments-via-opentelemetry), langfuse.com/docs/opentelemetry/get-started; pypi.org/project/arize-phoenix-otel, arize-phoenix.readthedocs.io/projects/otel; github.com/Arize-ai/openinference/tree/main/spec; arize.com/docs/phoenix (annotations, capture-feedback, datasets and experiments); docs.langchain.com/langsmith (evaluation-concepts, attach-user-feedback, feedback-data-format, presigned-feedback-tokens, compare-experiment-results, online evaluations); docs.braintrust.dev (evals, scorers, compare-experiments, feedback KB); docs.coreweave.com/weave (evaluations, feedback, scorers); mlflow.org/docs/latest/genai (feedback, expectations, evaluation datasets, comparing evaluation runs); github.com/open-telemetry/semantic-conventions-genai (evaluation event).
