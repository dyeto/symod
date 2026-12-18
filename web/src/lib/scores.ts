// Formatting of scores and of the trace list's score filter.
import type { Score, ScoreCondition, ScoreOp, ScoreSummary } from "./api";

const numFmt = new Intl.NumberFormat(undefined, { maximumFractionDigits: 3 });

export const formatNumber = (v: number) => numFmt.format(v);

/** A score's value as shown on a chip: 4, 0.82, ✓ or ✗. */
export function formatValue(v: number | boolean): string {
  if (typeof v === "boolean") return v ? "✓" : "✗";
  return formatNumber(v);
}

/** The average of a summary: a number, or the share of true for booleans. */
export function formatAvg(s: Pick<ScoreSummary, "is_bool">, avg: number | null): string {
  if (avg === null) return "—";
  return s.is_bool ? `${Math.round(avg * 100)}% true` : `avg ${formatNumber(avg)}`;
}

const OP_SIGN: Record<ScoreOp, string> = { lt: "<", lte: "≤", gt: ">", gte: "≥", eq: "=", label: "=" };

/** A filter as a chip text: "correctness < 3", "has_sources = true", "verdict = pass". */
export function conditionText(c: ScoreCondition): string {
  if (!c.op || c.arg === undefined) return `has ${c.name}`;
  return `${c.name} ${OP_SIGN[c.op]} ${c.arg}`;
}

const OPS: ScoreOp[] = ["lt", "lte", "gt", "gte", "eq", "label"];

/** Reads the score filter from the trace list's URL. */
export function readCondition(params: URLSearchParams): ScoreCondition | undefined {
  const name = params.get("score");
  if (!name) return undefined;
  const op = OPS.find((o) => params.has(o));
  return op ? { name, op, arg: params.get(op) ?? "" } : { name };
}

/** URL parameters of the trace list for a condition. */
export function conditionParams(c: ScoreCondition): Record<string, string> {
  const out: Record<string, string> = { score: c.name };
  if (c.op && c.arg !== undefined) out[c.op] = c.arg;
  return out;
}

/** The traces with the same value (or label) as this score. */
export function sameAs(s: Score): ScoreCondition {
  if (s.value !== undefined) return { name: s.name, op: "eq", arg: String(s.value) };
  return { name: s.name, op: "label", arg: s.label };
}

export const SOURCE_LABEL: Record<Score["source"], string> = { code: "code", human: "a person", llm: "an LLM" };
