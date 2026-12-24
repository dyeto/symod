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
  /** From symod.experiment.id and symod.experiment.item.id on the root span; the name is the run's. */
  experiment_id?: string;
  experiment_name?: string;
  item?: string;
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
  /** Scores of the trace and of its spans, trace scores first. */
  scores: Score[];
}

export type ScoreSource = "code" | "human" | "llm";

/** A score sent by the user's code: a value (number or boolean), a label, or both. */
export interface Score {
  scope: "trace" | "span" | "experiment" | "session";
  span_id?: string;
  name: string;
  value?: number | boolean;
  label?: string;
  explanation?: string;
  source: ScoreSource;
  created_at: number;
  updated_at: number;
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
  score?: ScoreCondition;
  /** Traces of an experiment run; with item, of one item. */
  experimentId?: string;
  item?: string;
  /** Name, session or model containing it, or trace ID starting with it. */
  q?: string;
  cursor?: string;
  limit?: number;
}

export type ScoreOp = "lt" | "lte" | "gt" | "gte" | "eq" | "label";

/** Traces with a score of that name (on the trace or a span); op and arg narrow it. eq takes a number, true or false. */
export interface ScoreCondition {
  name: string;
  op?: ScoreOp;
  arg?: string;
}

export function listTraces(p: ListParams): Promise<TraceList> {
  const q = new URLSearchParams();
  if (p.service) q.set("service", p.service);
  if (p.status) q.set("status", p.status);
  if (p.tool) q.set("tool", p.tool);
  if (p.tool && p.toolFailed) q.set("tool_failed", "1");
  if (p.score) {
    q.set("score", p.score.name);
    if (p.score.op && p.score.arg !== undefined) q.set(p.score.op, p.score.arg);
  }
  if (p.experimentId) q.set("experiment_id", p.experimentId);
  if (p.experimentId && p.item) q.set("item", p.item);
  if (p.q) q.set("q", p.q);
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

/** The viewer's UTC offset in minutes, so day buckets start at local midnight. */
const tzParam = () => String(-new Date().getTimezoneOffset());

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
  const q = new URLSearchParams({ range, tz: tzParam() });
  if (service) q.set("service", service);
  return get(`/api/stats?${q}`);
}

export type ScoreDirection = "higher" | "lower" | "none";

export interface ScoreSummary {
  name: string;
  direction: ScoreDirection;
  count: number;
  /** Scores with a value; avg is their average, the share of true for booleans. */
  values: number;
  is_bool: boolean;
  avg: number | null;
  labels: { label: string; count: number }[];
  other_labels: number;
  previous: { count: number; avg: number | null };
}

export interface ScoreBucket {
  t: number;
  count: number;
  values: number;
  avg: number | null;
  labels: Record<string, number>;
  other: number;
}

export interface ScoreDetail extends ScoreSummary {
  range: StatsRange;
  bucket_ns: number;
  /** 10th percentile of number values: the lowest 10% are at most this. */
  p10: number | null;
  series: ScoreBucket[];
}

/** has_scores: some exist on stored traces (of the project), maybe outside the window. */
export function listScores(
  range: StatsRange,
  service?: string,
): Promise<{ range: StatsRange; bucket_ns: number; scores: ScoreSummary[]; has_scores: boolean }> {
  const q = new URLSearchParams({ range, tz: tzParam() });
  if (service) q.set("service", service);
  return get(`/api/scores?${q}`);
}

export function getScore(name: string, range: StatsRange, service?: string): Promise<ScoreDetail> {
  const q = new URLSearchParams({ range, tz: tzParam() });
  if (service) q.set("service", service);
  return get(`/api/scores/${encodeURIComponent(name)}?${q}`);
}

export const setScoreDirection = (name: string, direction: ScoreDirection) =>
  request<{ direction: ScoreDirection }>("PUT", `/api/scores/${encodeURIComponent(name)}/direction`, { direction });

export const listServices = () => get<{ services: Service[] }>("/api/services").then((r) => r.services);

export interface User {
  id: number;
  username: string;
  /** Display name; empty means show the username. */
  name: string;
  role: Role;
  created_at: number;
  disabled?: boolean;
}

/** viewer reads; member also manages its API keys and settings; admin also every key and account. */
export type Role = "admin" | "member" | "viewer";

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
  /** The account that created the key; null once it is deleted. */
  created_by: number | null;
  created_by_name: string;
  created_at: number;
  last_used_at: number | null;
  revoked_at: number | null;
}

export const listApiKeys = () => get<{ keys: ApiKey[] }>("/api/keys").then((r) => r.keys);
export const createApiKey = (name: string) => request<{ key: string; api_key: ApiKey }>("POST", "/api/keys", { name });
export const revokeApiKey = (id: number) => request<void>("POST", `/api/keys/${id}/revoke`, {});
/** Only a revoked key can be deleted. */
export const deleteApiKey = (id: number) => request<void>("DELETE", `/api/keys/${id}`, {});

export const listUsers = () => get<{ users: User[] }>("/api/users").then((r) => r.users);
/** Creates an account with a generated password, returned once. */
export const createUser = (p: { username: string; name: string; role: Role }) => request<{ user: User; password: string }>("POST", "/api/users", p);
export const updateUser = (id: number, p: { name?: string; role?: Role; disabled?: boolean }) => request<User>("PATCH", `/api/users/${id}`, p);
/** A generated password, returned once; the account is logged out everywhere. */
export const resetUserPassword = (id: number) => request<{ password: string }>("POST", `/api/users/${id}/password`, {});
export const deleteUser = (id: number) => request<void>("DELETE", `/api/users/${id}`, {});

/** Name to show for a user. */
export const displayName = (u: User) => u.name || u.username;

/** The item scores of an experiment, by name: the latest trace of each item counts. */
export interface ItemScoreSummary {
  name: string;
  direction: ScoreDirection;
  count: number;
  values: number;
  is_bool: boolean;
  avg: number | null;
  labels: { label: string; count: number }[];
  other_labels: number;
}

/** One experiment run and its traces. Cost, tokens and errors count retries too. */
export interface ExperimentSummary {
  id: string;
  name: string;
  service: string;
  /** The JSON object sent by the user's code, if any. */
  metadata?: Record<string, unknown>;
  created_ns: number;
  /** When the run was marked ended; null otherwise. */
  ended_ns: number | null;
  /** 0 without traces. */
  first_ns: number;
  last_ns: number;
  end_ns: number;
  traces: number;
  items: number;
  errors: number;
  tokens_in: number;
  tokens_out: number;
  cost: number;
  unpriced: number;
  p50_ns: number;
  p95_ns: number;
  /** The experiment's own scores. */
  scores: Score[];
  item_scores: ItemScoreSummary[];
}

export interface ExperimentItem {
  item: string;
  /** The item's latest trace. */
  trace: TraceSummary;
  /** Traces of the item; more than 1 when retried. */
  runs: number;
  input: string;
  output: string;
  scores: Score[];
}

/** The summary covers every item; items is the page asked. */
export interface ExperimentDetail {
  experiment: ExperimentSummary;
  /** Other runs with the same name, most recent first. */
  other_runs: { id: string; created_ns: number }[];
  /** Items that match the search (all without one). */
  matched: number;
  items: ExperimentItem[];
  unassigned: TraceSummary[];
  unassigned_count: number;
}

export interface ScoreChange {
  name: string;
  direction: ScoreDirection;
  better: number;
  worse: number;
  same: number;
  /** For direction "none": items whose value changed. */
  changed: number;
}

/** One item in both experiments, with how many of its scores got worse or better. */
export interface ItemPair {
  item: string;
  a: ExperimentItem;
  b: ExperimentItem;
  worse: number;
  better: number;
}

/** Totals and counts cover every item; items and the "only in" lists are the first ones asked. */
export interface ExperimentComparison {
  a: ExperimentSummary;
  b: ExperimentSummary;
  both: number;
  /** Items in both that match the search (all without one). */
  matched: number;
  items: ItemPair[];
  only_a_count: number;
  only_b_count: number;
  only_a: ExperimentItem[];
  only_b: ExperimentItem[];
  changes: ScoreChange[];
}

/** worse | better | item | cost | duration | score:<name> */
export interface CompareParams {
  sort?: string;
  reverse?: boolean;
  limit?: number;
  onlyLimit?: number;
  q?: string;
}

export function listExperiments(p: { service?: string; name?: string; cursor?: string }): Promise<{ experiments: ExperimentSummary[]; next_cursor: string }> {
  const q = new URLSearchParams();
  if (p.service) q.set("service", p.service);
  if (p.name) q.set("name", p.name);
  if (p.cursor) q.set("cursor", p.cursor);
  return get(`/api/experiments?${q}`);
}

export interface ExperimentName {
  name: string;
  runs: number;
  last_ns: number;
}

export function listExperimentNames(service?: string): Promise<ExperimentName[]> {
  const q = service ? `?service=${encodeURIComponent(service)}` : "";
  return get<{ names: ExperimentName[] }>(`/api/experiment-names${q}`).then((r) => r.names);
}

/** An ID taken from a name may hold slashes: each part is encoded. */
const experimentURL = (id: string) => `/api/experiments/${id.split("/").map(encodeURIComponent).join("/")}`;

/** Deletes a run with its traces and scores. */
export const deleteExperiment = (id: string) => request<{ deleted_traces: number }>("DELETE", experimentURL(id), {});

/** item | duration | cost | status | score:<name> */
export interface ItemParams {
  sort?: string;
  desc?: boolean;
  limit?: number;
  q?: string;
}

export function getExperiment(id: string, p: ItemParams = {}): Promise<ExperimentDetail> {
  const q = new URLSearchParams();
  if (p.sort && p.sort !== "item") q.set("sort", p.sort);
  if (p.desc) q.set("desc", "1");
  if (p.limit) q.set("limit", String(p.limit));
  if (p.q) q.set("q", p.q);
  const qs = q.toString();
  return get(`${experimentURL(id)}${qs ? `?${qs}` : ""}`);
}

export function compareExperiments(a: string, b: string, p: CompareParams = {}): Promise<ExperimentComparison> {
  const q = new URLSearchParams({ a, b });
  if (p.sort) q.set("sort", p.sort);
  if (p.reverse) q.set("reverse", "1");
  if (p.limit) q.set("limit", String(p.limit));
  if (p.onlyLimit) q.set("only_limit", String(p.onlyLimit));
  if (p.q) q.set("q", p.q);
  return get(`/api/experiments/compare?${q}`);
}
