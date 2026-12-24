// Paths and formatting shared by the experiment pages.
import type { ItemScoreSummary, Score, ScoreDirection } from "./api";
import { formatNumber } from "./scores";

/** An experiment run's page, by its ID. An ID taken from a name may hold slashes: each part is encoded. */
export function experimentPath(id: string, service?: string | null): string {
  const q = service ? `?service=${encodeURIComponent(service)}` : "";
  return `/experiments/${id.split("/").map(encodeURIComponent).join("/")}${q}`;
}

/** The traces of an experiment run, or of one of its items. */
export function experimentTraces(id: string, item?: string): string {
  const q = new URLSearchParams({ experiment_id: id });
  if (item) q.set("item", item);
  return `/traces?${q}`;
}

/** An item score summary in a cell: the average, the share of true, or the top label. */
export function summaryText(s: ItemScoreSummary | undefined): string {
  if (!s) return "—";
  if (s.avg !== null) return s.is_bool ? `${Math.round(s.avg * 100)}%` : formatNumber(s.avg);
  if (s.labels.length > 0) {
    const total = s.labels.reduce((a, l) => a + l.count, 0) + s.other_labels;
    return `${s.labels[0].label} ${Math.round((s.labels[0].count / total) * 100)}%`;
  }
  return "—";
}

/** A score's value as a number for sorting and comparing: booleans are 1 and 0. */
export function scoreNumber(s: Score | undefined): number | undefined {
  if (!s || s.value === undefined) return undefined;
  return typeof s.value === "boolean" ? (s.value ? 1 : 0) : s.value;
}

/**
 * Whether going from a to b is better (true), worse (false), or neither
 * (null: equal, unknown, or no direction).
 */
export function better(a: number | undefined, b: number | undefined, direction: ScoreDirection): boolean | null {
  if (a === undefined || b === undefined || a === b || direction === "none") return null;
  return b > a === (direction === "higher");
}

/** Score names in a list of scores, sorted. */
export function scoreNames(lists: Score[][]): string[] {
  const names = new Set<string>();
  for (const l of lists) for (const s of l) names.add(s.name);
  return [...names].sort();
}
