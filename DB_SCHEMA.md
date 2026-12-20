# Database schema

SQLite (WAL). The server creates the tables and adds missing columns at startup (`internal/store`).
All times are Unix nanoseconds. Costs are in USD.

## Traces

### `spans`
One row per span, as received.

| Column | Type | Note |
|---|---|---|
| trace_id, span_id | TEXT | primary key |
| parent_id | TEXT | `''` for the root span |
| name | TEXT | |
| kind | TEXT | llm, tool, chain, agent, retriever, embedding, reranker, guardrail, evaluator, span |
| service | TEXT | project name |
| model | TEXT | `''` if none |
| start_ns, end_ns | INTEGER | |
| status | TEXT | unset, ok, error |
| status_message | TEXT | error message |
| tokens_in, tokens_out | INTEGER | |
| cache_read, cache_write | INTEGER | cached prompt tokens |
| cost | REAL | NULL = unknown price |
| session_id | TEXT | |
| experiment, item | TEXT | set for experiment runs |

Index: `spans_tool (name, status, trace_id) WHERE kind = 'tool'`.

### `payloads`
Large span content, kept apart from `spans`.

| Column | Type | Note |
|---|---|---|
| trace_id, span_id | TEXT | primary key, same as `spans` |
| data | TEXT | JSON: input, output, messages_in/out, tool, documents, attributes |

### `traces`
One row per trace, a summary computed from its spans on each insert.

| Column | Type | Note |
|---|---|---|
| trace_id | TEXT | primary key |
| name, service | TEXT | taken from the root span |
| root_kind | TEXT | kind of the root span |
| start_ns, end_ns | INTEGER | |
| status | TEXT | error if any span failed |
| span_count, llm_count, tool_count | INTEGER | an LLM call traced twice counts once |
| tokens_in, tokens_out | INTEGER | same rule |
| model | TEXT | model of the earliest span that has one |
| session_id | TEXT | |
| ingested_at | INTEGER | |
| cost | REAL | total of priced spans |
| unpriced | INTEGER | spans with tokens but no price |
| experiment, item | TEXT | |

Indexes: `traces_start`, `traces_service_start`, `traces_session`, `traces_experiment`.

## Scores

### `scores`

| Column | Type | Note |
|---|---|---|
| scope | TEXT | trace, span, experiment, session |
| target | TEXT | trace ID (trace and span scores), experiment name or session ID |
| span_id | TEXT | only for span scores, else `''` |
| name | TEXT | |
| value | REAL | NULL if the score is only a label |
| is_bool | INTEGER | 1 = value is true/false (1/0) |
| label, explanation | TEXT | |
| source | TEXT | who wrote the score (SDK, API…) |
| created_at, updated_at | INTEGER | |

Primary key: `(scope, target, span_id, name)`. Indexes: `scores_value`, `scores_label`.

### `score_names`

| Column | Type | Note |
|---|---|---|
| name | TEXT | primary key |
| direction | TEXT | higher, lower, none: which way is better |

## Auth

### `users`

| Column | Type | Note |
|---|---|---|
| id | INTEGER | primary key |
| username | TEXT | unique, case-insensitive |
| name | TEXT | display name |
| password_hash | TEXT | |
| role | TEXT | admin, member, viewer |
| created_at | INTEGER | |
| disabled | INTEGER | 1 = cannot log in |

### `login_sessions`
Browser sessions; deleted with the user.

| Column | Type | Note |
|---|---|---|
| token_hash | TEXT | primary key; the cookie token is never stored |
| user_id | INTEGER | → `users.id` |
| created_at, expires_at | INTEGER | |

### `api_keys`
Keys for `/v1/*` (ingest, scores).

| Column | Type | Note |
|---|---|---|
| id | INTEGER | primary key |
| name | TEXT | |
| prefix | TEXT | first characters, shown in the UI |
| key_hash | TEXT | unique; the key itself is never stored |
| created_by | INTEGER | → `users.id`, NULL once the user is deleted |
| created_at, last_used_at, revoked_at | INTEGER | NULL = never used / still active |
