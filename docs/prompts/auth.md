# Prompt: add authentication to Symod

You are working on Symod, a lightweight, self-hosted monitoring tool for LLM and tool calls (Go backend, React UI embedded in one binary, SQLite). Read `CONTEXT.md`, `ARCHI.md` and `DESIGN.md` first. Add authentication. Keep Symod light: no new service, no new infrastructure, everything in the existing SQLite database and the single binary.

Start with a single admin account, with a design that makes multi-user a small step later.

## Goals

1. Protect the UI and the REST API with user accounts (one admin account at first).
2. Protect trace ingestion (`/v1/traces`) with API keys, separate from user logins.
3. Off by default, so local use stays frictionless: turned on with one variable.

## Switch

- `SYMOD_ENABLE_AUTH` = `true` | `false`, default `false`.
- When it is `false` and `SYMOD_HOST` is not a loopback address (as in Docker), log a warning at startup that anyone who can reach the port can read the traces.

## Accounts

- New tables (in `internal/store`, through the existing migration mechanism):
  - `users`: id, username (unique, case-insensitive, used to log in), name (display name, optional: the UI shows the username when it is empty), password_hash, role (`admin` | `viewer`, only `admin` used for now), created_at, disabled.
  - `sessions`: token_hash (SHA-256 of the token), user_id, created_at, expires_at.
  - `api_keys`: id, name, prefix (first characters, for display), key_hash (SHA-256), created_by, created_at, last_used_at, revoked_at.
- Passwords: argon2id (`golang.org/x/crypto/argon2`) with a random salt and parameters stored in the hash string. Minimum 10 characters. Never log passwords or tokens.

## First run

- When auth is on and no user exists, the UI shows a "Create the admin account" page (username, display name, password).
- To stop the first visitor of a public server from taking the admin account, setup needs a **setup token**: random, printed in the server log at startup ("Open http://…/setup?token=…"), valid until the admin is created.
- For automated deploys, also accept `SYMOD_ADMIN_USER` + `SYMOD_ADMIN_PASSWORD` to create the admin at startup if no user exists. These variables are ignored once a user exists.

## Login sessions

- `POST /api/auth/login`, `POST /api/auth/logout`, `GET /api/auth/me` (username, display name, role), `PATCH /api/auth/me` (change own display name), `POST /api/auth/password` (change own password, requires the current one).
- On login: a 32-byte random token in a cookie `symod_session`: `HttpOnly`, `SameSite=Lax`, `Path=/`, `Secure` when the request is HTTPS (TLS or `X-Forwarded-Proto: https`). Only its hash is stored.
- Sessions last `SYMOD_SESSION_DAYS` days (default `7`), counted from login and not extended on use: after that, log in again. The cookie's `Max-Age` matches. An invalid value stops startup with a clear error. Logout and password change delete the user's sessions (password change keeps the current one).
- CSRF: `SameSite=Lax` plus, on every state-changing API request, require `Content-Type: application/json` and check that `Origin` (when present) matches the host.

## API keys for ingestion

- Format: `smd_` + 32 random bytes in base62 or hex. Shown in full only once, at creation.
- Accepted on `/v1/traces` as `Authorization: Bearer <key>` (what `OTEL_EXPORTER_OTLP_HEADERS="Authorization=Bearer%20<key>"` sends) and as `x-api-key: <key>`.
- Lookup by hash, reject revoked keys. Update `last_used_at` at most once a minute per key, without slowing ingestion.
- Ingestion with a missing or wrong key: `401` with a short JSON error. CORS preflight must allow the `Authorization` and `x-api-key` headers.
- An API key only allows ingestion. It does not open the UI or `/api`.
- Optional `SYMOD_INGEST_KEY`: a key from the environment, accepted alongside the stored ones (for deploys that set things up without the UI).

## What stays public

- `GET /api/health`.
- The UI's static files (the app must load to show the login page).
- Everything else under `/api` requires a session: `401` without one. The UI then goes to `/login` and back to the page it came from after login.

## UI

- Pages: `/login`, `/setup` (first run).
- A "Settings" item in the sidebar (bottom, above the theme switch) with two sections:
  - **Account**: username, display name (editable), change password, log out.
  - **API keys**: list (name, prefix, created, last used), create (name → shows the key once with a copy button and a warning that it won't be shown again), revoke (with confirmation), delete once revoked (with confirmation).
- The ingestion snippets in the empty state and the "no sessions" page show the `Authorization` header when auth is on.
- Follow `DESIGN.md` (zinc + teal, Inter, the existing components). Show the user menu (display name, log out) in the sidebar footer when auth is on; hide all of this when auth is off.

## Recovery

- `symod user add|set-password|list|delete <username>`: subcommands of the same binary, on the database in `SYMOD_DB`, through `docker exec` with Docker. Every account is an admin. The password is asked twice (hidden) in a terminal or read from standard input; `-g`/`--generate` generates one (12 characters, base58) and prints it once. `set-password` and `delete` log the account out everywhere; the last account cannot be deleted; API keys stay.

## Security headers

- On every response: `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, `X-Frame-Options: DENY` (or `frame-ancestors 'none'` in a CSP).

## Later, not now (keep the design ready for it)

- More users with roles (`admin` manages users and keys, `viewer` reads), invitations.
- User management in the UI, and OIDC / SSO. The README says they are coming soon.

## Tests

- `SYMOD_ENABLE_AUTH` unset and `false`: everything open as today; `true`: everything below applies; an invalid value stops startup with a clear error.
- Setup: refused without the token or with a wrong one, refused once a user exists, `SYMOD_ADMIN_*` bootstrap.
- Login: success, wrong password, unknown user, logout, expired session (not extended by use), `SYMOD_SESSION_DAYS`, password change revokes other sessions, display name change.
- API: `401` without a session on every route except health; `200` with one; CSRF checks on state-changing requests.
- Ingestion: `401` without a key, with a wrong key, with a revoked key; `200` with a stored key, with `SYMOD_INGEST_KEY`, with both header forms; an API key does not open `/api`.
- Passwords and keys are stored hashed only (read the database in the test).
- `user` subcommands: rules on add, duplicate names, set-password logs out, delete keeps keys and refuses the last account, generated passwords.

## Docs

- README: a "Security" section rewrite (`SYMOD_ENABLE_AUTH`, first run with the setup token, API keys, the `OTEL_EXPORTER_OTLP_HEADERS` example, the `user` commands, user management in the UI and SSO coming soon). Update the Docker run example.
- ARCHI.md: the auth design and the new tables. DESIGN.md: the login, setup and Settings pages.
- CONTEXT.md: the decision (accounts in SQLite, single admin first, API keys for ingestion, setup token).

## Constraints

- Go 1.23.9 (`GOTOOLCHAIN=local`). Only new dependency allowed: `golang.org/x/crypto`.
- Existing databases must keep working (migrations), and existing traces stay.
- Run `make test` and check the pages in the browser, light and dark.
- Don't commit: leave the changes for review.
