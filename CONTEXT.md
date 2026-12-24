# symod: context

## Goal
A lightweight, self-hostable tool for monitoring LLM calls and tool calls, with experiments/evals later (like Langfuse, but light).
Used in my own projects first, then released as open source.

## Why
- Langfuse is too heavy to self-host (Postgres, ClickHouse, Redis, S3, worker).
- Phoenix is light but uses the ELv2 license and is Python-centric.

## Decisions
- **Name:** Symod as the display name (UI, docs); lowercase `symod` for the binary, module, env vars and image. Brandable, deliberately not descriptive. The folder was renamed from `llexp`.
- **Scope:** monitoring first, experiments later.
- **Open source:** yes, Apache-2.0.
- **Go module:** `github.com/dyeto/symod`.
- **Stack:** Go backend, React + Tailwind + shadcn/ui UI (see ARCHI.md).
- **Shape:** one Go binary, SQLite, zero config, one port (default `8338`), configured with environment variables.
- **Distribution:** Docker first; other channels may come later.
- **Ingest:** OTLP; OpenInference attributes; OTel GenAI (`gen_ai.*`) postponed until that convention is stable. Traces need no SDK: OpenTelemetry and OpenInference do it. The Python SDK (`sdk/python`) only wraps them in `register()`, and adds `score()` and `run_experiment()`.
- **Key UI:** a timeline built for agent and tool calls (LLM → tool → LLM), as polished as Langfuse or better.
- **Design:** teal accent on a zinc base, Inter + JetBrains Mono (see DESIGN.md).
- **Security:** accounts in SQLite (no extra service), off by default and turned on with `SYMOD_ENABLE_AUTH=true`. The first account is created from a setup link with a token printed in the log; more accounts in Settings → Users or with the `symod user` commands, with a role: viewer, member or admin. Ingestion uses API keys (`smd_…`, stored hashed), separate from logins. SSO later. No telemetry, ever.
- **Scores:** sent by the user's code through `POST /v1/scores` only, not in the traces (as every tool studied does; see `docs/prompts/evals.md`). A value (number or boolean) and/or a label, no declared type; which way is better is a setting per name. An experiment run has its own ID and row (`experiments`), as in Langfuse, LangSmith, Phoenix and Braintrust: its traces carry root span attributes (`symod.experiment.id`, `symod.experiment.name`, `symod.experiment.item.id`), set with plain OpenTelemetry or by the Python SDK (`sdk/python`), so two runs of the same name stay apart. Run metadata is only what the user passes: the SDK collects nothing on its own (no git commit, model or version), since it cannot know whether the running code matches a commit. Retention (`SYMOD_RETENTION`) never deletes experiment runs; a user deletes them from the UI. Symod stores no datasets and runs nothing.
- **Release:** `ghcr.io/dyeto/symod`, amd64 + arm64, GitHub Actions, semver tags.
- **MVP scope:** see ARCHI.md › MVP. Local run first; GitHub, CI and publishing later.

## Open questions
- `symod` was free on PyPI on 2026-12-18 (for the Python SDK).
- Final check only (fixtures cover dev testing): an LLM API key and Python 3.10+ (current: 3.9.6).
