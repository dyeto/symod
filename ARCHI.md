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
  - **2nd: OTel GenAI** (`gen_ai.*`, used by OpenLLMetry and the official OTel instrumentors): the long-term standard, still experimental. Postponed until it is stable.
  - Spans with unknown attributes are still stored and shown as generic spans.
- **Write path:** async batching (e.g. every 500 ms or 1,000 spans) so ingest never blocks on disk.
- **Store:** SQLite in WAL mode. Large payloads (prompts, outputs) go in a separate table, optionally compressed.
- **UI:** a trace list (filter by model, status, latency, cost), a trace detail view as an agent timeline (LLM → tool → LLM) or a graph of its steps (built in the browser from the spans, no extra API; `web/src/lib/graph.ts` and `layout.ts`), and a span view (messages, tool arguments and results, tokens).
- **Cost:** an embedded price table per model, which users can override with a config file.
- **Grouping:** OTel resource `service.name` = project (filter). OpenInference `session.id` = conversation (v0.1).
- **Live updates:** the UI polls every few seconds (MVP); SSE later.
- **Limits:** reject OTLP requests > 10 MB; truncate stored input/output > 1 MB and flag them `truncated`.
- **Scores:** `POST /v1/scores` (API key, like `/v1/traces`; no CORS, so the key stays out of browsers), JSON only, one score or `{"scores": [...]}` (up to 1000, 1 MB), all stored or none. Exactly one target: `trace_id` (with an optional `span_id`), `experiment_id` (a run) or `session_id`. A `value` (number or boolean) and/or a `label`, an `explanation`, a `source` (`code`, `human`, `llm`). Same target and name replaces the score. A name's values are numbers or booleans, set by the first one stored (the write runs in a `BEGIN IMMEDIATE` transaction: it waits for the span writer instead of failing with SQLITE_BUSY, and two first scores of a name cannot race). `DELETE /v1/scores` removes one. Reading, with a login: scores in `GET /api/traces/{id}`; `GET /api/traces?score=<name>&lt|lte|gt|gte|eq|label=`; `GET /api/scores?range=&tz=&service=` (per name: count, average or share of true, top 10 labels, previous window; trace and span scores of traces started in the window); `GET /api/scores/{name}` (adds the series and the 10th percentile); `PUT /api/scores/{name}/direction` (`higher`, `lower`, `none`). Session scores are stored but not shown yet.
- **Experiments:** an experiment run is a row of `experiments`. The root span attributes `symod.experiment.id`, `symod.experiment.name` and `symod.experiment.item.id` (string or number, trimmed, cut to 200 characters; without an ID the name is the ID, without a name the ID is the name; the ID `compare` is refused and the span stored outside any run, with a warning) give the span its `experiment_id` and `item`, copied to the trace like `session.id` (the earliest span that has them); the span writer creates the run in the same transaction if it does not exist (`created_at` = the span's start; a run without a project gets the span's). `PUT /v1/experiments/{id...}` (API key, no CORS, JSON, 1 MB): `{name, service?, metadata?, ended?}` creates the run (`created_at` = now) or updates it (keeps its name, takes the project if it had none, replaces the metadata if sent, a JSON object of at most 64 KB, sets `ended_at` if `ended`). Reading, with a login: `GET /api/experiments?service=&name=&cursor=` (runs, most recently created first, `service` and `name` on the run; with ID, name, metadata, created, ended; a run without traces counts 0: traces, items, errors, cost, p50/p95 of every trace, retries included; the experiment's own scores; a summary of each item score over the latest trace of each item), `GET /api/experiment-names?service=` (names with their run count, most recently run first), `GET /api/experiments/{id...}?sort=&desc=&limit=&q=` (an ID taken from a name may hold slashes; the other runs of the same name, the 20 most recent; the summary over every item, then a page of items, 50 by default, at most 500, sorted by `item` (natural order, default), `duration`, `cost`, `status` or `score:<name>` (value, else label; without it last), `desc=1` to flip, `q` to keep the item IDs containing it; each with its latest trace, its run count, the input and output of its root span or else of the earliest non-LLM span that has them, cut to 500 characters and read for the page only, and its trace scores; up to 100 traces without an item), `GET /api/experiments/compare?a=&b=&sort=&reverse=&limit=&q=&only_limit=` (both summaries; per score, the items better, worse or the same by its direction; the counts of items in both and in one only; then only the first `limit` items in both, 25 by default, at most 500, ranked by `sort`: `worse` (default: most scores worse, then the largest drop, each drop scaled by the score's range over both experiments), `better`, `score:<name>`, `duration`, `cost` or `item`, `reverse=1` to flip, `q` to keep the item IDs containing it; and the first `only_limit` items of each "only in" list. Counts always cover every item, without a cap: ranking loads only each item's latest trace and score values, and the inputs, cut to 200 characters, and full scores are read for the returned rows only). `GET /api/traces` takes `experiment_id=` and `item=`; trace summaries carry `experiment_name`. `DELETE /api/experiments/{id...}` (member or admin) deletes the run's traces with their spans, payloads and trace and span scores, 500 traces per transaction, then its experiment scores and the run, last.

## Data model (minimal)
- `traces(id, name, start, end, status, tokens_in, tokens_out, cost, tags)`
- `spans(id, trace_id, parent_id, kind[llm|tool|chain|retriever], name, model, start, end, status, tokens, cost)`
- `payloads(span_id, input, output, attributes_json)`
- `scores(scope[trace|span|experiment|session], target, span_id, name, value, is_bool, label, explanation, source, created_at, updated_at)`, keyed by (scope, target, span_id, name); `score_names(name, direction)`, a row only when the direction is not the default (higher). Scores are not tied to traces by a foreign key: they may arrive first. Retention and the experiment delete remove the scores of the traces they delete.
- `experiments(id, name, service, metadata, created_at, ended_at)`, one row per run; `spans.experiment_id`, `spans.item`, `traces.experiment_id`, `traces.item` (`''` when absent); indexes `traces (experiment_id, start_ns) WHERE experiment_id != ''` and `traces (start_ns) WHERE experiment_id = ''` (retention). The whole schema is `CREATE ... IF NOT EXISTS`, with no migrations yet: the first schema change after a real release will need versioned migrations.
- **Retention:** `SYMOD_RETENTION` (days or a Go duration, at least 1 hour; off by default). At startup and every hour, the traces started before the cutoff and outside experiment runs are deleted with their spans, payloads and trace and span scores, 500 per transaction under the write lock; then the scores of their sessions left without traces. Experiment runs are only deleted from the UI. No `VACUUM`: the file stops growing but does not shrink. All times in the database are Unix nanoseconds (`DB_SCHEMA.md`).

## Stack (decided: Go + React)
- **Go:** a static binary, cheap concurrency, and an easy OTLP protobuf import.
- **SQLite:** `modernc.org/sqlite` (pure Go, no CGO), so cross-compiling stays easy.
- **HTTP:** Go standard library `net/http` (no framework).
- **UI:** React + Vite + TypeScript + Tailwind CSS + shadcn/ui (Radix), TanStack Table and TanStack Query, embedded with `go:embed`. Goal: polish on par with Langfuse or better (dark and light following the system, dense, fast).
- **Layout:** `cmd/symod`, `internal/{ingest,store,api,auth,server}`, `web/`.
- **Distribution:** Docker image first (`docker run -p 8338:8338 -v symod-data:/data ghcr.io/dyeto/symod`). Later, maybe: GitHub release binaries, Homebrew, a `pip install symod` wrapper.
- **Config:** environment variables only: `SYMOD_PORT` (default `8338`), `SYMOD_HOST` (default `127.0.0.1`; `0.0.0.0` in Docker), `SYMOD_DB` (default `./symod.db`; `/data/symod.db` in Docker), `SYMOD_PRICES` (optional JSON file of model prices, merged over the built-in table), `SYMOD_ENABLE_AUTH` (default `false`), `SYMOD_SESSION_DAYS` (default `7`), `SYMOD_ADMIN_USER` + `SYMOD_ADMIN_PASSWORD`, `SYMOD_INGEST_KEY`.

## MVP (before v0.1)
- In: OTLP/HTTP ingest (protobuf + JSON), OpenInference adapter, SQLite store (`SYMOD_DB`), size limits, trace list (polling, `service.name` filter), trace timeline, span detail.
- Out: auth, search, retention, GenAI adapter, CLI commands.
- Added after the MVP: cost, a dashboard and sessions.
  - Cost per span: the reported `llm.cost.total`, else tokens × the embedded price table (`internal/pricing`), with exact model-name matching. The cost is stored when the span arrives. Spans without a price are repriced at startup.
  - Dashboard: `GET /api/stats?range=24h|7d|30d&tz=&service=`. It returns totals versus the previous window, a series in hourly or daily buckets aligned to the viewer's timezone, usage by model, by project and by tool (calls, failures, average and p95 duration, nearest rank), and the most expensive traces. A trace counts in the window it started in.
  - Sessions: traces grouped by their `session.id`. `GET /api/sessions?service=&cursor=` lists them by last activity; `GET /api/sessions/{id}` returns the summary and up to 500 turns, oldest first. A turn's input is the last user message of its first LLM call, and its output the last text of its last LLM call, falling back to the root span's input and output. Each turn also lists its tool calls (name, time, status; at most 200); arguments and results are read from the trace when the user opens them.
- Ship: **local run first**: `make dev` (Go server + Vite dev server) and `make build` (one binary with the UI embedded). Dockerfile (multi-stage) built and run locally.
- Later (after MVP): GitHub repo, CI, GHCR publishing, multi-arch images.
- Test: fake OTLP JSON fixtures (OpenInference attributes, agent → LLM → tool → LLM, plus errors, large payloads and unknown attributes), used in Go tests and sent with `make seed` (curl to `/v1/traces`) for UI work. A real LangChain run once at the end to confirm the fixtures are realistic.

## Roadmap
1. **v0.1:** MVP + cost and dashboard + sessions + authentication (done).
2. **v0.2:** agent graph and tool stats, search, user management in the UI, retention (done); Postgres option.
3. **Later:** OTel GenAI adapter, once the convention is stable.
4. **v0.3:** scores, experiments and the Python SDK (`sdk/python`, done on `feat/evals`, `docs/prompts/evals.md`); later LLM-as-judge and manual scores.
- **Python SDK** (`sdk/python`, package `symod`, Python 3.10+, its own version, released by a `py-vX.Y.Z` tag to PyPI through trusted publishing): `register()` sets an OpenTelemetry tracer provider exporting to `/v1/traces` and turns on the installed OpenInference instrumentations (entry point group `openinference_instrumentor`); calling it again swaps the exporter and the resource of the same provider, since OpenTelemetry keeps the first global one. `score()` posts to `/v1/scores` (standard library only). `run_experiment()` runs items with asyncio (sync functions in threads, with the OpenTelemetry context), a new run ID (`uuid4`) per call, announced with `PUT /v1/experiments` (name, project, metadata) and marked ended after the span flush, one root span per item with the three experiment attributes, the span ending when the task does; scorers run with OpenInference tracing suppressed. Its tests start a real symod binary built from the same commit; the `sdk-python` workflow (one workflow per SDK language) runs them on Python 3.10 and 3.13 when `sdk/python`, the server code or `go.mod` changes, and publishes on a `py-v*` tag.
5. Later: a thin native SDK (`symod.trace()`) for apps that don't use OTel.

## Security & privacy
- Authentication (`internal/auth`), off by default, on with `SYMOD_ENABLE_AUTH=true`. Everything lives in SQLite, in the same binary:
  - `users(id, username UNIQUE COLLATE NOCASE, name, password_hash, role, created_at, disabled)`: `role` is `viewer` (reads; may only change its own name and password), `member` (also API keys, revoking only its own, and settings) or `admin` (also every key and account); `disabled` logs out and blocks login. Passwords: argon2id (19 MiB, 2 passes), at least 10 characters.
  - `login_sessions(token_hash, user_id, created_at, expires_at)`: named so it is not confused with conversation sessions. The cookie `symod_session` holds a 32-byte random token; only its SHA-256 is stored. Sessions last `SYMOD_SESSION_DAYS` from login and are not extended. A password change logs out the user's other sessions.
  - `api_keys(id, name, prefix, key_hash, created_by, created_at, last_used_at, revoked_at)`: ingest keys `smd_` + 64 hex characters, shown once, stored as SHA-256. `last_used_at` is written at most once a minute per key, off the request path.
- First account: from `SYMOD_ADMIN_USER`/`SYMOD_ADMIN_PASSWORD` at startup, or else through `/setup` with a one-time token printed in the log.
- One middleware (`auth.Wrap`, around the whole mux in `internal/server`) adds security headers (`nosniff`, `Referrer-Policy: same-origin`, `X-Frame-Options: DENY`) and, with auth on: `/v1/*` needs an API key (`Authorization: Bearer` or `x-api-key`; CORS preflights pass); `/api/*` needs a login session, except `health`, `auth/status`, `auth/login` and `auth/setup`; state-changing `/api` calls must be `application/json` with a matching `Origin` (CSRF), and are refused to viewers except `auth/logout`, `auth/me` and `auth/password`. The role is read from the database on every request, so a change applies at once. The UI's static files stay public, so the login page can load.
- Routes: `GET /api/auth/status`, `POST /api/auth/setup|login|logout|password`, `GET|PATCH /api/auth/me`, `GET|POST /api/keys`, `POST /api/keys/{id}/revoke`, `DELETE /api/keys/{id}` (revoked keys only; members and admins, a member only on its own keys; keys list `created_by` and `created_by_name`), and for admins `GET|POST /api/users` (the password is generated and returned once), `PATCH /api/users/{id}` (`name`, `role`, `disabled`), `POST /api/users/{id}/password` (a generated password, returned once; logs out everywhere), `DELETE /api/users/{id}`. An admin cannot change its own role, disable, reset or delete itself there; the last active admin cannot be demoted, disabled or deleted (checked in a `BEGIN IMMEDIATE` transaction).
- Accounts: `symod user add|set-password|list|delete`, on the database in `SYMOD_DB` (the server need not run). `add` requires `--role`. The password is asked twice (hidden) in a terminal or read from standard input; `-g` generates one (12 characters, base58). Changing a password or deleting an account logs it out; the last active admin cannot be deleted; API keys outlive the account that created them.
- Later: SSO (OIDC).
- CORS is enabled only on `/v1/traces` (browser exporters); the API is not readable from other origins.
- No phone-home: symod sends no telemetry or data anywhere.

## Repo & release
- `git init`, README (quick start + security), LICENSE (Apache-2.0).
- Frontend package manager: npm.
- Image: `ghcr.io/dyeto/symod`, multi-arch (amd64 + arm64).
- CI (GitHub Actions): tests + build on every push and pull request. The image is published only for a version tag `vX.Y.Z`: `X.Y.Z`, `X.Y` and `latest` (the last release).
- Versioning: semver, git tags (`v0.1.0`).

## Out of scope (for now)
Multi-tenant setups, RBAC, ClickHouse, high-scale ingest.
