import type { Span } from "./api";

export interface SpanNode {
  span: Span;
  depth: number;
  children: SpanNode[];
}

/**
 * Builds the span tree. Spans whose parent is missing (not received yet, or
 * from another service) become roots. Children are ordered by start time.
 */
export function buildTree(spans: Span[]): SpanNode[] {
  const nodes = new Map<string, SpanNode>();
  for (const s of spans) nodes.set(s.span_id, { span: s, depth: 0, children: [] });
  const roots: SpanNode[] = [];
  for (const n of nodes.values()) {
    const parent = n.span.parent_id ? nodes.get(n.span.parent_id) : undefined;
    if (parent && parent !== n) parent.children.push(n);
    else roots.push(n);
  }
  const byStart = (a: SpanNode, b: SpanNode) => a.span.start_ns - b.span.start_ns;
  const setDepth = (list: SpanNode[], depth: number) => {
    list.sort(byStart);
    for (const n of list) {
      n.depth = depth;
      setDepth(n.children, depth + 1);
    }
  };
  setDepth(roots, 0);
  return roots;
}

/** Flattens the tree in display order, skipping children of collapsed nodes. */
export function flatten(roots: SpanNode[], collapsed: Set<string>): SpanNode[] {
  const out: SpanNode[] = [];
  const walk = (list: SpanNode[]) => {
    for (const n of list) {
      out.push(n);
      if (!collapsed.has(n.span.span_id)) walk(n.children);
    }
  };
  walk(roots);
  return out;
}
