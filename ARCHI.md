# symod: architecture

## Principles
- One binary, one process, one SQLite file. Zero config.
- One port for everything (OTLP ingest, API, UI): default `8338`, configurable with `SYMOD_PORT`. Apps point their exporter to `OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:8338`.
- Ingest standard OpenTelemetry data. No custom SDKs at first.
- Light enough to run on a laptop; good enough for a small team's server.

## Overview
```
 app (LangChain, OpenAI, Anthropic, ...)
   └─ OTel instrumentor (OpenLLMetry / OpenInference)
        │ OTLP/HTTP (protobuf + JSON), port 8338
        ▼
┌───────────────────── symod (single binary) ─────────────────────┐
│ ingest     OTLP receiver → normalizer (adapters per convention) │
│ queue      in-memory channel → batch writer                     │
│ store      SQLite (WAL) + FTS5 search                           │
│ api        REST/JSON  (/api/traces, /api/spans, ...)            │
│ ui         embedded React SPA, same port (:8338)                │
│ jobs       retention cleanup, cost calculation                  │
└─────────────────────────────────────────────────────────────────┘
```

## Components
- **Ingest:** `POST /v1/traces` (OTLP). Adapters map instrumentor attributes to one internal model (model, prompt, completion, tool calls, tokens, cost).
  - **1st: OpenInference** (`openinference.span.kind`, `llm.*`, `tool.*`): best LangChain and agent coverage, stable conventions.
  - **2nd: OTel GenAI** (`gen_ai.*`, used by OpenLLMetry and the official OTel instrumentors): the long-term standard, still experimental.
  - Spans with unknown attributes are still stored and shown as generic spans.
- **Write path:** async batching (e.g. every 500 ms or 1,000 spans) so ingest never blocks on disk.
- **Store:** SQLite in WAL mode. Large payloads (prompts, outputs) go in a separate table, optionally compressed.
- **UI:** a trace list (filter by model, status, latency, cost), a trace detail view as an agent timeline (LLM → tool → LLM), and a span view (messages, tool arguments and results, tokens).
- **Cost:** an embedded price table per model, which users can override with a config file.
- **Grouping:** OTel resource `service.name` = project (filter). OpenInference `session.id` = conversation (v0.1).
- **Live updates:** the UI polls every few seconds (MVP); SSE later.
- **Limits:** reject OTLP requests > 10 MB; truncate stored input/output > 1 MB and flag them `truncated`.

## Data model (minimal)
- `traces(id, name, start, end, status, tokens_in, tokens_out, cost, tags)`
- `spans(id, trace_id, parent_id, kind[llm|tool|chain|retriever], name, model, start, end, status, tokens, cost)`
- `payloads(span_id, input, output, attributes_json)`
- Later: `datasets`, `dataset_items`, `experiments`, `runs`, `scores`.

## Stack (decided: Go + React)
- **Go:** a static binary, cheap concurrency, and an easy OTLP protobuf import.
- **SQLite:** `modernc.org/sqlite` (pure Go, no CGO), so cross-compiling stays easy.
- **HTTP:** Go standard library `net/http` (no framework).
- **UI:** React + Vite + TypeScript + Tailwind CSS + shadcn/ui (Radix), TanStack Table and TanStack Query, embedded with `go:embed`. Goal: polish on par with Langfuse or better (dark and light following the system, dense, fast).
- **Layout:** `cmd/symod`, `internal/{ingest,store,api}`, `web/`.
- **Distribution:** Docker image first (`docker run -p 8338:8338 -v symod-data:/data ghcr.io/dyeto/symod`). Later, maybe: GitHub release binaries, Homebrew, a `pip install symod` wrapper.
- **Config:** environment variables only: `SYMOD_PORT` (default `8338`), `SYMOD_HOST` (default `127.0.0.1`; `0.0.0.0` in Docker), `SYMOD_DB` (default `./symod.db`; `/data/symod.db` in Docker), `SYMOD_PRICES` (optional JSON file of model prices, merged over the built-in table).

## MVP (before v0.1)
- In: OTLP/HTTP ingest (protobuf + JSON), OpenInference adapter, SQLite store (`SYMOD_DB`), size limits, trace list (polling, `service.name` filter), trace timeline, span detail.
- Out: auth, search, retention, GenAI adapter, CLI commands.
- Added after the MVP: cost, a dashboard and sessions.
  - Cost per span: the reported `llm.cost.total`, else tokens × the embedded price table (`internal/pricing`), with exact model-name matching. The cost is stored when the span arrives. Spans without a price are repriced at startup.
  - Dashboard: `GET /api/stats?range=24h|7d|30d&tz=&service=`. It returns totals versus the previous window, a series in hourly or daily buckets aligned to the viewer's timezone, usage by model and by project, and the most expensive traces. A trace counts in the window it started in.
  - Sessions: traces grouped by their `session.id`. `GET /api/sessions?service=&cursor=` lists them by last activity; `GET /api/sessions/{id}` returns the summary and up to 500 turns, oldest first. A turn's input is the last user message of its first LLM call, and its output the last text of its last LLM call, falling back to the root span's input and output.
- Ship: **local run first**: `make dev` (Go server + Vite dev server) and `make build` (one binary with the UI embedded). Dockerfile (multi-stage) built and run locally.
- Later (after MVP): GitHub repo, CI, GHCR publishing, multi-arch images.
- Test: fake OTLP JSON fixtures (OpenInference attributes, agent → LLM → tool → LLM, plus errors, large payloads and unknown attributes), used in Go tests and sent with `make seed` (curl to `/v1/traces`) for UI work. A real LangChain run once at the end to confirm the fixtures are realistic.

## Roadmap
1. **v0.1:** MVP + cost and dashboard + sessions (done).
2. **v0.2:** OTel GenAI adapter, search, retention policy, optional basic auth, Postgres option.
3. **v0.3:** experiments (datasets, run a prompt or model across a dataset, compare runs, scores and LLM-as-judge).
4. Later: a thin native SDK (`symod.trace()`) for apps that don't use OTel.

## Security & privacy
- MVP has no auth: anyone who can reach the port can send traces and read prompts. symod listens on `127.0.0.1` by default, and the README warns to run it locally or behind a private network or proxy. Basic auth in v0.2.
- CORS is enabled only on `/v1/traces` (browser exporters); the API is not readable from other origins.
- No phone-home: symod sends no telemetry or data anywhere.

## Repo & release
- `git init`, README (quick start + security warning), LICENSE (Apache-2.0).
- Frontend package manager: npm.
- Image: `ghcr.io/dyeto/symod`, multi-arch (amd64 + arm64).
- CI (GitHub Actions): tests + build on push; publish the image on tags.
- Versioning: semver, git tags (`v0.1.0`).

## Out of scope (for now)
Multi-tenant setups, RBAC, ClickHouse, high-scale ingest.
