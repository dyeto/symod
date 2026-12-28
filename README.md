<img src="docs/images/logo.svg" alt="" width="64">

# Symod

Symod ("see-mod", as in *see model*): lightweight, self-hosted tracing for LLM apps and agents. One binary, one SQLite file.

symod receives OpenTelemetry traces (OTLP/HTTP) and shows every LLM call, tool call and retrieval as a timeline built for agent loops, and as a graph of the agent's steps with their time, cost and errors.

![Demo: the dashboard, a LangGraph trace and its graph, then two experiment runs compared](docs/gifs/demo.gif)

| Dashboard | Trace | Agent graph |
| --- | --- | --- |
| [![Dashboard: cost, tokens, errors and latency, by model, project and tool](docs/images/dashboard.png)](docs/images/dashboard.png) | [![A LangGraph trace: the timeline of its steps and the messages of an LLM call](docs/images/trace.png)](docs/images/trace.png) | [![The same trace as a graph of the agent's steps](docs/images/trace-graph.png)](docs/images/trace-graph.png) |

> **Status:** early (v0.4). The database and APIs may change between versions until 1.0; upgrading may then need a fresh database.

## Quick start

1. Start symod:

   ```sh
   docker run -d -p 127.0.0.1:8338:8338 -v symod-data:/data ghcr.io/dyeto/symod:latest
   ```

2. Send traces from your app:

   ```sh
   pip install "symod[langchain]"   # or symod[openai], symod[anthropic]
   ```

   ```python
   import symod
   symod.register(project="my-agent")
   # ...then run your LangChain or LangGraph code as usual.
   ```

3. Open <http://localhost:8338>.

`127.0.0.1` keeps symod reachable from your machine only. To share it with a team, turn on logins: see [Security](#security). The image is built for linux/amd64 and arm64; to build symod from source, see [Development](#development).

## Send traces from your app

With the [Python SDK](sdk/python), as in the quick start. On another host or with logins on:

```python
symod.register(base_url="https://symod.example.com", project="my-agent", api_key="smd_...")
```

### Without the SDK

symod reads [OpenInference](https://github.com/Arize-ai/openinference) attributes. Example with LangChain:

```sh
pip install openinference-instrumentation-langchain opentelemetry-sdk opentelemetry-exporter-otlp-proto-http
```

```python
from opentelemetry.sdk.resources import Resource
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor
from opentelemetry.exporter.otlp.proto.http.trace_exporter import OTLPSpanExporter
from openinference.instrumentation.langchain import LangChainInstrumentor

provider = TracerProvider(resource=Resource.create({"service.name": "my-agent"}))
provider.add_span_processor(BatchSpanProcessor(OTLPSpanExporter("http://localhost:8338/v1/traces")))
LangChainInstrumentor().instrument(tracer_provider=provider)
```

Any OpenTelemetry SDK works by pointing its exporter at symod:

```sh
export OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=http://localhost:8338/v1/traces
export OTEL_EXPORTER_OTLP_TRACES_PROTOCOL=http/protobuf
```

Spans without OpenInference attributes are kept and shown as generic spans. `service.name` is used as the project.

### Sessions

Traces that carry the same `session.id` form a session: the Sessions page shows them in order, as a conversation, with each turn's question, tool calls, answer, tokens and cost. Pass your conversation ID on every turn. With LangChain or LangGraph (`create_agent` included), with the SDK registered or OpenInference set up by hand (`thread_id` and `conversation_id` work too):

```python
agent.invoke({"messages": [...]}, config={"metadata": {"session_id": conversation_id}})
```

With OpenInference in any framework, wrap the call in `with using_session(conversation_id):` (from `openinference.instrumentation`). With plain OpenTelemetry, set the `session.id` attribute on the root span.

![A session shown as a conversation: each turn's question, tool calls, answer, tokens and cost](docs/images/session.png)

### Scores

A score is a mark your code puts on a trace: a user's thumbs down, a check, a test result. With the SDK:

```python
symod.score("has_sources", "Source:" in answer)  # inside the traced call
trace_id = symod.current_trace_id()               # keep it to score later
symod.score("user_feedback", False, source="human", trace_id=trace_id)
```

Without it, send it to `POST /v1/scores` (with the API key when auth is on):

```python
from opentelemetry import trace
import requests

# Inside the traced call. Keep the ID to score later, e.g. when the user answers.
trace_id = format(trace.get_current_span().get_span_context().trace_id, "032x")

requests.post(
    "http://localhost:8338/v1/scores",
    headers={"Authorization": "Bearer smd_..."},  # when auth is on
    json={"trace_id": trace_id, "name": "user_feedback", "value": False, "source": "human"},
)
```

- `value` is a number (`4`, `0.82`) or a boolean; `label` is a short text (`"pass"`, `"off_topic"`). Give one or both.
- Optional: `span_id` to score one span, `explanation`, and `source` (`code`, the default, `human` or `llm`).
- Send `{"scores": [...]}` for up to 1000 at once; one invalid score refuses the whole batch, with its `index` in the error.
- Sending the same `name` again on the same trace (or span) replaces the score. A score may arrive before its trace.
- A name holds numbers or booleans, set by its first value. `DELETE /v1/scores` with `trace_id`, `span_id` if any, and `name` removes one.
- Send scores from your back end: the API key also accepts traces, so it must not be in a web page.

Scores show on the trace, filter the trace list, and the Scores page shows each one over time: the average (or share of true) and the labels, with the change against the previous period. Set there whether higher or lower is better, to color the changes.

### Experiments

An experiment run is one pass of a dataset through your agent: one trace per item, whose root span carries `symod.experiment.id` (one per run), `symod.experiment.name` and `symod.experiment.item.id`. Runs of the same name stay apart, and Symod compares two runs item by item. With the SDK, which runs the items concurrently, traces each one, runs your scorers and sends the scores:

```python
def correct(output, expected):
    return output == expected

symod.run_experiment("prompt-v2", data=dataset, task=lambda item: agent.invoke(item["input"]), scorers=[correct],
                     metadata={"model": "gpt-4o"})  # stored once with the run
```

Without it:

```python
import uuid
from opentelemetry import trace
import requests

run_id = uuid.uuid4().hex  # a new one for each run
tracer = trace.get_tracer("experiments")
for item in dataset:
    with tracer.start_as_current_span("item") as span:
        span.set_attribute("symod.experiment.id", run_id)
        span.set_attribute("symod.experiment.name", "prompt-v2")
        span.set_attribute("symod.experiment.item.id", item["id"])  # the same in every run
        output = agent.invoke(item["input"])
        trace_id = format(span.get_span_context().trace_id, "032x")
    requests.post("http://localhost:8338/v1/scores",
                  json={"trace_id": trace_id, "name": "correct", "value": output == item["expected"]})
```

- Scores on an item's trace are its item scores; a score for the whole run (an F1, a pass rate) is sent with `"experiment_id": "<run ID>"` instead of `trace_id`.
- Without `symod.experiment.id`, the name is the ID: every run of that name goes into one run.
- `PUT /v1/experiments/<run ID>` (API key) with `{"name": "...", "metadata": {...}}` stores the run's metadata, shown on its page; `{"name": "...", "ended": true}` marks it ended. The SDK does both.
- Run an item again in the same run and its latest trace counts; every trace counts in cost and errors.
- The Experiments page lists the runs, newest first, with a name filter. Tick two to compare: totals side by side, then each item `A → B`, green when better and red when worse by the score's direction (set on the Scores page). A member or admin can delete a run, with its traces and scores.

![Two experiment runs compared: items better or worse by score, experiment and item scores, cost and latency](docs/images/compare.png)

## Configuration

Environment variables only:

| Variable      | Default                                      | Description                    |
|---------------|----------------------------------------------|--------------------------------|
| `SYMOD_PORT`  | `8338`                                       | Port for ingest, API and UI    |
| `SYMOD_HOST`  | `127.0.0.1` (`0.0.0.0` in Docker)            | Interface to listen on         |
| `SYMOD_DB`    | `./symod.db` (`/data/symod.db` in Docker)    | SQLite database file           |
| `SYMOD_PRICES`| none                                         | JSON file of extra model prices |
| `SYMOD_ENABLE_AUTH` | `false`                                | `true` to require a login and API keys (see [Security](#security)) |
| `SYMOD_SESSION_DAYS` | `7`                                    | Login session length in days |
| `SYMOD_ADMIN_USER`, `SYMOD_ADMIN_PASSWORD` | none             | Create the admin account at startup, if none exists |
| `SYMOD_INGEST_KEY` | none                                     | An API key from the environment, accepted on `/v1/traces` |
| `SYMOD_RETENTION` | none (keep everything)                    | Delete traces older than this: days (`30d`) or hours (`720h`), at least 1 hour |

**Retention.** With `SYMOD_RETENTION`, symod deletes older traces at startup and every hour, with their scores. Experiment runs are never deleted this way: delete them from their page. SQLite reuses the freed space, so the file stops growing, but it does not shrink. To shrink it, stop symod and run `sqlite3 symod.db VACUUM`.

Limits: OTLP requests over 10 MB are rejected (HTTP 413). Inputs, outputs and message contents over 1 MB are truncated and marked as such in the UI.

## Cost

The dashboard and trace list show the cost of each LLM call in USD.

- If the instrumentation reports a cost (`llm.cost.total`), Symod uses it.
- Otherwise Symod computes it from the token counts (cache reads and writes included) and a built-in price table: [`internal/pricing/prices.json`](internal/pricing/prices.json).
- Model names are matched exactly, after dropping provider prefixes and date or version suffixes (`anthropic/claude-sonnet-4-5-20250929` → `claude-sonnet-4-5`). There is no fuzzy matching, because `o3-pro` priced as `o3` would be ten times too low.
- A model without a price is shown as "no price" and counted separately, never as $0.
- A model ending in `:free` (OpenRouter's free variants) costs $0.

The built-in prices are a starting point. Check them against your provider's price page. To add or override models, write a file in the same format and point `SYMOD_PRICES` to it:

```json
{ "models": { "my-finetune": { "input": 0.5, "output": 1.5, "cache_read": 0.05 } } }
```

With Docker, mount the file: `-v $PWD/prices.json:/prices.json:ro -e SYMOD_PRICES=/prices.json`.

Prices are in USD per million tokens. `cache_read` and `cache_write` default to `input`. A cost is fixed when its span arrives. On startup, Symod prices stored spans that had no price before, so adding a model and restarting fills in its past cost. Tiered prices (for example, above a context size) are not modeled.

## Security

Authentication is **off by default**, so local use needs no login. Without it, anyone who can reach the port can send traces and read every prompt and response. By default symod only listens on `127.0.0.1`; when it listens elsewhere (as in Docker) with auth off, it logs a warning at startup.

### Turn authentication on

Set `SYMOD_ENABLE_AUTH=true`. Then:

![Settings: users with their roles](docs/images/users.png)

- The UI and the API need a login. Sessions last `SYMOD_SESSION_DAYS` days (default 7) from login, then you log in again.
- Apps need an **API key** to send traces.

**First run.** With no account yet, symod prints a setup link in its log:

```
WARN no account yet: open this link to create the admin account url=http://localhost:8338/setup?token=…
```

Open it to create the admin account (with Docker: `docker logs <container>`). The token stops the first visitor of a public server from taking the account. For automated deploys, set `SYMOD_ADMIN_USER` and `SYMOD_ADMIN_PASSWORD` instead: the account is created at startup, and the variables are ignored once an account exists.

**API keys.** Create one per app in **Settings → API keys**. A key is shown once, and only its hash is stored. It can only send traces and scores (`/v1/*`): it does not open the UI or the API. With the SDK, pass it as `api_key=` or set `SYMOD_API_KEY`:

```python
symod.register()  # reads SYMOD_BASE_URL, SYMOD_API_KEY and SYMOD_PROJECT
```

Without the SDK, send it with your exporter: `export OTEL_EXPORTER_OTLP_HEADERS="Authorization=Bearer%20smd_…"`, or in Python `OTLPSpanExporter(endpoint, headers={"Authorization": "Bearer smd_…"})`. symod also accepts the `x-api-key` header. To set a key without the UI, use `SYMOD_INGEST_KEY` (at least 20 characters); it works alongside the keys created in Settings.

**Accounts** have a role: a **viewer** reads everything and changes nothing; a **member** also creates API keys, revokes its own and changes settings (a score's direction); an **admin** also manages every key and account. Admins manage accounts in Settings → Users: add one (its password is generated and shown once), change its role, reset its password (a new one, shown once; the account is logged out everywhere), disable or delete it. An admin cannot change its own role, disable or delete itself, and the last active admin stays. The API keys of a disabled or deleted account keep working.

On the server, with Docker through `docker exec`:

```
docker exec -it <container> symod user add alice --role member   # asks for the password twice
docker exec <container> symod user add bob --role viewer -g      # -g: generates one and prints it once
docker exec -it <container> symod user set-password alice     # also for a forgotten password; logs out everywhere
docker exec <container> symod user list
docker exec <container> symod user delete bob                 # not the last active admin; its API keys keep working
```

`--role` (`viewer`, `member` or `admin`) is required. Without a terminal, the password is read from standard input: `echo "$PW" | docker exec -i <container> symod user add alice --role member`.

**Passwords** are hashed with argon2id and must have at least 10 characters. Session cookies are `HttpOnly` and `SameSite=Lax`, and `Secure` behind HTTPS (directly or through a proxy that sets `X-Forwarded-Proto`). State-changing API calls must be same-origin JSON.

**Coming soon:** single sign-on (SSO).

symod sends no telemetry and makes no outbound connections.

## Development

Requirements: Go 1.23+ and Node 20.19+.

```sh
make build   # bin/symod with the UI embedded; run ./bin/symod, then open http://localhost:8338
make docker  # the image, as symod:dev; make docker-run starts it with the symod-data volume
make dev     # Go server on :8338 + Vite dev server with live reload on :5173
make test    # Go tests + UI type check
make seed    # send fixtures (testdata/otlp) to a running symod
make seed-history   # a week of varied traces, for the dashboard
make help    # all targets
```

Layout: `cmd/symod` (entry point), `internal/ingest` (OTLP decoding, OpenInference adapter), `internal/store` (SQLite, batched writer), `internal/api` (REST API), `web/` (React UI). See [ARCHI.md](ARCHI.md) and [DESIGN.md](DESIGN.md).

## License

[Apache-2.0](LICENSE)
