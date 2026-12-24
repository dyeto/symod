# Prompt: experiment runs and trace retention

> Status: done on `feat/experiment-runs`.

Symod has no users yet: change the schema as if it had always been this way. No migration, no compatibility with SDK 0.1.x. Read `CONTEXT.md`, `ARCHI.md`, `DESIGN.md` and `DB_SCHEMA.md` first.

## Why

- Today an experiment is identified by its name only. Running the same name twice merges both runs, and the experiment scores of the second run overwrite those of the first.
- The run's metadata is copied onto every item's root span, and nothing shows it.
- A future retention policy would delete experiment traces, and with them the experiments.

As Langfuse, LangSmith, Phoenix and Braintrust do, a run gets its own ID and its own row. Retention never touches experiments: only a user deletes them, from the UI.

## Concepts

- **Experiment run** (in the UI: "experiment"): one pass of a dataset, identified by an **experiment ID**. A **name** groups the runs of the same evaluation. Two runs can share a name.
- **Item**: unchanged. One trace per item, item IDs stable across runs.
- **Metadata**: only what the user passes. The SDK collects nothing on its own: no git commit, model or version.

## Data

New table, in the base schema (`internal/store`):

```sql
CREATE TABLE IF NOT EXISTS experiments (
	id         TEXT PRIMARY KEY,          -- experiment ID
	name       TEXT NOT NULL,
	service    TEXT NOT NULL DEFAULT '',
	metadata   TEXT NOT NULL DEFAULT '',  -- JSON object from the user, '' if none
	created_at INTEGER NOT NULL,          -- ns
	ended_at   INTEGER                    -- ns, NULL while running or if never ended
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS experiments_name ON experiments (name, created_at);
CREATE INDEX IF NOT EXISTS experiments_created ON experiments (created_at DESC);
```

Column changes:
- In `spans` and `traces`, replace `experiment` with `experiment_id`, a reference to `experiments.id`, `''` when the span or trace is not in a run. `item` is unchanged.
- The index `traces_experiment` is now on `(experiment_id, start_ns) WHERE experiment_id != ''`.
- New partial index `traces_retention ON traces (start_ns) WHERE experiment_id = ''`, so retention does not scan past old experiment traces on every batch.
- Remove the `migrations` list, `migrate()` and the separate `indexes` constant: every column is already in `CREATE TABLE`, and the `traces_experiment` index moves into the base schema. The whole schema is then `schema` + `authSchema` + `scoreSchema`, all `CREATE ... IF NOT EXISTS`. The first schema change after a real release will need a versioned migration system.

Consequences:
- Experiment scores keep `scope = 'experiment'`, with `target` = experiment ID.
- Update `DB_SCHEMA.md`.

## Ingest

- **Root span attributes:** `symod.experiment.id` (new), `symod.experiment.name`, `symod.experiment.item.id`.
- **Without an experiment ID but with a name** (plain OpenTelemetry): experiment ID = name, which gives one run per name. This is documented as a convenience: send an experiment ID to keep runs apart. **With an ID but no name:** name = ID.
- **The experiment ID is validated** like an item ID: a string or a number, trimmed, at most 200 characters.
- **Run row on insert:** the span writer's `Insert` adds the run row in the same transaction when it does not exist yet: `INSERT ... ON CONFLICT DO NOTHING`, with name, service and `created_at` = the span's start. If the same experiment ID arrives with another name, the first one is kept.
- **The `metadata` attribute** is no longer read for experiments.

## HTTP API

**Ingest side (API key):**
- `PUT /v1/experiments/{id}` with a JSON body `{"name", "service"?, "metadata"?, "ended"?: true}`. It creates the run (`created_at` = now) or updates it: an existing run keeps its name, metadata is replaced if sent, `ended_at` = now if `ended`. Name and metadata are validated: name 1 to 200 characters, metadata a JSON object of at most 64 KB. Same auth, limits and no-CORS rule as `/v1/scores`.
- `POST /v1/scores` and `DELETE /v1/scores`: the target field `experiment` becomes `experiment_id`, the experiment ID. A score on an unknown run is still accepted, since it may arrive before the run, as is already true for trace scores.

**Read side (login):**
- `GET /api/experiments?service=&name=&cursor=`: one row per run from the `experiments` table (ID, name, metadata, created, ended, plus today's numbers from its traces), most recently created first. A run without traces yet (PUT sent, spans not arrived) is listed with 0 items. `service=` filters on `experiments.service`. `name=` keeps the runs of one name.
- `GET /api/experiment-names?service=`: the experiment names with their number of runs, most recently run first, for the name selector. Outside `/api/experiments/` so it cannot clash with an experiment ID.
- `GET /api/experiments/{id}`: same as today, plus the metadata and the other runs of the same name (ID and date, the 20 most recent).
- `GET /api/experiments/compare?a=&b=`: `a` and `b` are experiment IDs.
- `GET /api/traces`: `experiment=` becomes `experiment_id=`. Trace summaries (list and detail) gain `experiment_name`, by a `LEFT JOIN` on `experiments`, for the trace list chip and the trace page.
- **`DELETE /api/experiments/{id}`** (member or admin; viewers are already blocked): deletes the run's traces, spans, payloads, their trace and span scores, the experiment scores and the run row, in batches of 500 traces per transaction under `writeMu`, the run row last, so an interrupted delete leaves the run visible and can be run again. Spans of the run that arrive afterwards create it again; that is accepted. Returns the number of traces deleted.
- The route stays `{id...}` (slashes allowed). The experiment ID `compare` is refused at ingest, so the known "experiment named compare" bug disappears. The span is then stored as an ordinary trace, with a warning in the log.

## Retention

- **`SYMOD_RETENTION`**: a number of days (`30d`) or a Go duration (`720h`), at least 1 hour. Off by default, which means keep everything. An invalid or too short value stops the server at startup.
- **When:** a goroutine runs at startup, then every hour. It stops with the server.
- **What it deletes:** traces with `start_ns < now - retention` and `experiment_id = ''`, chosen from `traces` (not `spans`, whose child spans carry no experiment ID), with all their spans, payloads, trace and span scores. Session scores are deleted only for the sessions of the traces deleted in this pass that have no trace left: a session score may arrive before its traces and must not be deleted then. It works in batches of 500 traces per transaction under `writeMu` so ingest keeps flowing, and logs the totals.
- **Never deleted:** experiment traces, experiment runs and their scores.
- **Free space:** SQLite reuses the freed pages, but the file does not shrink. There is no `VACUUM`, and the README says so.
- **UI:** nothing for now. The README documents the setting.

## UI

- **Experiments list:**
  - one row per run, with a "Run" column for the date;
  - a name selector next to the title, like the project selector: "All experiments", then each name with its number of runs (`eval-v2 (3)`), in the URL as `?name=`; changing the project keeps the name only if it still exists in that project;
  - the Compare checkboxes are unchanged and pick two runs;
  - picking a name then ticking two of its runs is the main use case: compare a run with the previous one.
- **Experiment page (`/experiments/:id`):**
  - the line of numbers gains the metadata as `key: value` pairs, cut to the width, full JSON on hover;
  - an "Other runs" menu lists the runs of the same name, one click to compare with the current one;
  - a "Delete" button (member or admin), with a confirm dialog that gives the number of traces.
- **Compare:** `?a=&b=` are experiment IDs; the heading shows each run's name and date. The rest is unchanged.
- **Trace page:** the link goes to the run, labeled with `experiment_name`. **Trace list:** the filter is `?experiment_id=`, and its chip shows the run's name.
- **Routes:** keep `experiments/compare` before `experiments/*` (IDs taken from a name may hold slashes); `lib/experiments.ts` builds the paths from the ID.
- **Texts:** the list subtitle ("Traces grouped by symod.experiment.name") and the empty state's plain OpenTelemetry hint mention `symod.experiment.id`.
- Follow `DESIGN.md`, reuse `Menu`, `ConfirmButton` or the user dialogs, and the light and dark rules.

## Python SDK 0.2.0

- `run_experiment(name, data, task, scorers, experiment_scorers, max_concurrency, metadata)` keeps its signature.
- **At start:** generate the experiment ID (`uuid4().hex`), then `PUT /v1/experiments/{id}` with name, service (the provider's `service.name`) and metadata. If this call fails, log it and go on: the spans will create the run anyway, without metadata.
- **On each item's root span:** add `symod.experiment.id`. Remove the `metadata` attribute.
- **Scores:** experiment scores are sent with `experiment_id = <experiment ID>`. `symod.score(..., experiment_id=)` replaces `experiment=`.
- **At the end:** after the scores and the span flush (`force_flush`), call `PUT ... {"ended": true}`.
- **`ExperimentResult`:** gains `id`, and `url` uses the experiment ID.
- Update the README (plain OpenTelemetry: add `symod.experiment.id`; needs a Symod server with experiment IDs), then bump to 0.2.0. The release tag comes later, only on request. SDK 0.1.x no longer works with this server: accepted.

## Tests

- **Update the existing tests** (store, API, compare, scores, SDK) to the new fields.
- **Ingest:** `symod.experiment.id` read and validated; fallbacks (no ID: name; no name: ID); `compare` refused.
- **Store:**
  - two runs of the same name stay apart (list, detail, scores);
  - the run row is created by spans alone, and metadata comes from `PUT`;
  - delete removes everything for the run and nothing else;
  - retention deletes old non-experiment traces with their scores and orphan session scores, keeps experiment traces, and works in batches; a session score sent before its traces is kept.
- **API:**
  - `PUT /v1/experiments` validation and auth;
  - `DELETE /api/experiments/{id}` roles (viewer 403);
  - `GET /api/traces?experiment_id=` and `experiment_name` in summaries;
  - `GET /api/experiment-names` counts and the `service=` filter.
- **SDK** against the real binary: two runs with the same name give two runs, each with its own experiment scores and metadata.
- **Gates:** the full `go test -race`, `go vet`, `npm run build` and `tsc`, and the SDK tests on Python 3.10 and 3.13.

## Docs

- `README` (experiments with the plain OpenTelemetry example, retention and the note on file size), `ARCHI.md` (tables, endpoints, retention), `DESIGN.md` (pages), `DB_SCHEMA.md`, `CONTEXT.md` (decisions: experiment ID, no auto metadata, experiments never deleted by retention).

## Out of scope

- Datasets stored in Symod.
- Retention for experiments.
- `VACUUM`.
- Showing the retention setting in the UI.
- A run summary frozen at the end of the run.
