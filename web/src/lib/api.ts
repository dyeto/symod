// Types and fetchers for symod's REST API (see internal/api and internal/model).

export type Kind =
  | "llm"
  | "tool"
  | "chain"
  | "agent"
  | "retriever"
  | "embedding"
  | "reranker"
  | "guardrail"
  | "evaluator"
  | "span";

export type Status = "ok" | "error" | "unset";

export interface TraceSummary {
  trace_id: string;
  name: string;
  service: string;
  root_kind: Kind;
  start_ns: number;
  end_ns: number;
  status: Status;
  span_count: number;
  llm_count: number;
  tool_count: number;
  tokens_in: number;
  tokens_out: number;
  model: string;
  session_id: string;
  /** USD; spans without a known price are left out and counted in unpriced. */
  cost: number;
  unpriced: number;
}

export interface ToolCall {
  id?: string;
  name: string;
  arguments?: string;
}

export interface Message {
  role: string;
  content?: string;
  name?: string;
  tool_call_id?: string;
  tool_calls?: ToolCall[];
}

export interface SpanEvent {
  name: string;
  time_ns: number;
  attributes?: Record<string, unknown>;
}

export interface Payload {
  input?: string;
  input_mime?: string;
  output?: string;
  output_mime?: string;
  messages_in?: Message[];
  messages_out?: Message[];
  tool?: { name: string; description?: string; parameters?: string };
  documents?: { id?: string; content?: string; score?: number }[];
  attributes?: Record<string, unknown>;
  events?: SpanEvent[];
  truncated?: Record<string, number>;
}

export interface Span {
  trace_id: string;
  span_id: string;
  parent_id?: string;
  name: string;
  kind: Kind;
  service: string;
  model?: string;
  start_ns: number;
  end_ns: number;
  status: Status;
  status_message?: string;
  tokens_in: number;
  tokens_out: number;
  cache_read?: number;
  cache_write?: number;
  cost?: number;
  session_id?: string;
  payload: Payload;
}

export interface TraceList {
  traces: TraceSummary[];
  next_cursor: string;
}

export interface TraceDetail {
  trace: TraceSummary;
  spans: Span[];
}

export interface Service {
  name: string;
  traces: number;
}

export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}

/** Fired when the API answers 401: the login session ended. */
export const UNAUTHORIZED_EVENT = "symod:unauthorized";

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  // Every state-changing call sends JSON: the server refuses others (CSRF check).
  const res = await fetch(path, {
    method,
    headers: method === "GET" ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!res.ok) {
    let msg = res.statusText;
    try {
      msg = (await res.json()).error ?? msg;
    } catch {
      /* not JSON */
    }
    if (res.status === 401 && !path.startsWith("/api/auth/")) window.dispatchEvent(new Event(UNAUTHORIZED_EVENT));
    throw new ApiError(res.status, msg);
  }
  if (res.status === 204) return undefined as T;
  return res.json() as Promise<T>;
}

const get = <T>(path: string) => request<T>("GET", path);

export interface ListParams {
  service?: string;
  status?: string;
  /** Traces that called this tool; with toolFailed, where it failed. */
  tool?: string;
  toolFailed?: boolean;
  cursor?: string;
  limit?: number;
}

export function listTraces(p: ListParams): Promise<TraceList> {
  const q = new URLSearchParams();
  if (p.service) q.set("service", p.service);
  if (p.status) q.set("status", p.status);
  if (p.tool) q.set("tool", p.tool);
  if (p.tool && p.toolFailed) q.set("tool_failed", "1");
  if (p.cursor) q.set("cursor", p.cursor);
  q.set("limit", String(p.limit ?? 50));
  return get(`/api/traces?${q}`);
}

export const getTrace = (id: string) => get<TraceDetail>(`/api/traces/${encodeURIComponent(id)}`);

export interface SessionSummary {
  session_id: string;
  service: string;
  traces: number;
  errors: number;
  start_ns: number;
  end_ns: number;
  /** Start of the latest trace. */
  last_ns: number;
  tokens_in: number;
  tokens_out: number;
  cost: number;
  unpriced: number;
}

/** One trace of a session, with the user's message and the model's answer. */
export interface Turn extends TraceSummary {
  input: string;
  output: string;
  error?: string;
  /** The first tool calls, in order (tool_count has the total). Arguments and results are in the trace. */
  tools: TurnTool[];
}

export interface TurnTool {
  span_id: string;
  name: string;
  start_ns: number;
  end_ns: number;
  status: Status;
}

export interface SessionList {
  sessions: SessionSummary[];
  next_cursor: string;
}

export interface SessionDetail {
  session: SessionSummary;
  turns: Turn[];
}

export function listSessions(p: { service?: string; cursor?: string; limit?: number }): Promise<SessionList> {
  const q = new URLSearchParams();
  if (p.service) q.set("service", p.service);
  if (p.cursor) q.set("cursor", p.cursor);
  q.set("limit", String(p.limit ?? 50));
  return get(`/api/sessions?${q}`);
}

export const getSession = (id: string) => get<SessionDetail>(`/api/sessions/${encodeURIComponent(id)}`);

export type StatsRange = "24h" | "7d" | "30d";

export interface StatsTotals {
  traces: number;
  errors: number;
  llm_calls: number;
  tokens_in: number;
  tokens_out: number;
  cache_read: number;
  cost: number;
  unpriced: number;
  p50_ns: number;
  p95_ns: number;
}

export interface StatsBucket {
  t: number;
  traces: number;
  errors: number;
  tokens_in: number;
  tokens_out: number;
  cost: number;
}

export interface ModelStats {
  model: string;
  calls: number;
  tokens_in: number;
  tokens_out: number;
  cost: number;
  unpriced: number;
}

export interface ServiceStats {
  service: string;
  traces: number;
  errors: number;
  tokens_in: number;
  tokens_out: number;
  cost: number;
}

export interface ToolStats {
  name: string;
  calls: number;
  errors: number;
  traces: number;
  failed_traces: number;
  avg_ns: number;
  p95_ns: number;
}

export interface Stats {
  range: StatsRange;
  bucket_ns: number;
  totals: StatsTotals;
  previous: StatsTotals;
  series: StatsBucket[];
  models: ModelStats[];
  services: ServiceStats[];
  tools: ToolStats[];
  top_traces: TraceSummary[];
}

export function getStats(range: StatsRange, service?: string): Promise<Stats> {
  const q = new URLSearchParams({ range, tz: String(-new Date().getTimezoneOffset()) });
  if (service) q.set("service", service);
  return get(`/api/stats?${q}`);
}

export const listServices = () => get<{ services: Service[] }>("/api/services").then((r) => r.services);

export interface User {
  id: number;
  username: string;
  /** Display name; empty means show the username. */
  name: string;
  role: "admin" | "viewer";
  created_at: number;
}

export interface AuthStatus {
  enabled: boolean;
  setup_required: boolean;
  user: User | null;
}

export const getAuthStatus = () => get<AuthStatus>("/api/auth/status");
export const login = (username: string, password: string) => request<User>("POST", "/api/auth/login", { username, password });
export const setupAdmin = (p: { token: string; username: string; name: string; password: string }) =>
  request<User>("POST", "/api/auth/setup", p);
export const logout = () => request<void>("POST", "/api/auth/logout", {});
export const updateMe = (name: string) => request<User>("PATCH", "/api/auth/me", { name });
export const changePassword = (current_password: string, new_password: string) =>
  request<void>("POST", "/api/auth/password", { current_password, new_password });

export interface ApiKey {
  id: number;
  name: string;
  prefix: string;
  created_at: number;
  last_used_at: number | null;
  revoked_at: number | null;
}

export const listApiKeys = () => get<{ keys: ApiKey[] }>("/api/keys").then((r) => r.keys);
export const createApiKey = (name: string) => request<{ key: string; api_key: ApiKey }>("POST", "/api/keys", { name });
export const revokeApiKey = (id: number) => request<void>("POST", `/api/keys/${id}/revoke`, {});
/** Only a revoked key can be deleted. */
export const deleteApiKey = (id: number) => request<void>("DELETE", `/api/keys/${id}`, {});

/** Name to show for a user. */
export const displayName = (u: User) => u.name || u.username;
