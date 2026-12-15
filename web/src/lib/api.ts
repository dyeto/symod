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

async function get<T>(path: string): Promise<T> {
  const res = await fetch(path);
  if (!res.ok) {
    let msg = res.statusText;
    try {
      msg = (await res.json()).error ?? msg;
    } catch {
      /* not JSON */
    }
    throw new ApiError(res.status, msg);
  }
  return res.json() as Promise<T>;
}

export interface ListParams {
  service?: string;
  status?: string;
  cursor?: string;
  limit?: number;
}

export function listTraces(p: ListParams): Promise<TraceList> {
  const q = new URLSearchParams();
  if (p.service) q.set("service", p.service);
  if (p.status) q.set("status", p.status);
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

export interface Stats {
  range: StatsRange;
  bucket_ns: number;
  totals: StatsTotals;
  previous: StatsTotals;
  series: StatsBucket[];
  models: ModelStats[];
  services: ServiceStats[];
  top_traces: TraceSummary[];
}

export function getStats(range: StatsRange, service?: string): Promise<Stats> {
  const q = new URLSearchParams({ range, tz: String(-new Date().getTimezoneOffset()) });
  if (service) q.set("service", service);
  return get(`/api/stats?${q}`);
}

export const listServices = () => get<{ services: Service[] }>("/api/services").then((r) => r.services);
