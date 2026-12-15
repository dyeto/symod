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
- **Ingest:** OTLP; OpenInference attributes first, OTel GenAI (`gen_ai.*`) second. No custom SDKs.
- **Key UI:** a timeline built for agent and tool calls (LLM → tool → LLM), as polished as Langfuse or better.
- **Design:** teal accent on a zinc base, Inter + JetBrains Mono (see DESIGN.md).
- **Security:** no auth in MVP (README warning), basic auth in v0.2. No telemetry, ever.
- **Release:** `ghcr.io/dyeto/symod`, amd64 + arm64, GitHub Actions, semver tags.
- **MVP scope:** see ARCHI.md › MVP. Local run first; GitHub, CI and publishing later.

## Open questions
- If a pip wrapper ever ships: check `symod` is free on PyPI.
- Final check only (fixtures cover dev testing): an LLM API key and Python 3.10+ (current: 3.9.6).
