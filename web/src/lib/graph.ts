// Turns a trace into the graph of what the agent did. Pure functions, no UI.
//
// A step is an LLM call, a tool call, a retrieval…, or a node of the user's
// own LangGraph graph. Spans that only wrap a step are not drawn. The order
// comes from the spans' times: B follows A when B starts after A ended, with
// nothing in between. Steps that overlap ran in parallel.
import type { Kind, Span } from "./api";
import type { SpanNode } from "./tree";

export interface Step {
  /** Span opened when the step is selected. */
  span: Span;
  name: string;
  kind: Kind;
  /** Where a nested step ran (a sub-agent, a graph node), if not at the top level. */
  scope: string;
  /** Steps with the same key are one node in the aggregated view. */
  key: string;
  duration: number;
  tokens: number;
  cost: number;
  unpriced: number;
  error: boolean;
  /** The step contains other steps (a sub-agent): its duration includes theirs. */
  container: boolean;
}

export interface StepGraph {
  /** In order of start. */
  steps: Step[];
  /** Pairs of indexes in steps. */
  edges: [number, number][];
  /** Steps that nothing precedes, and that nothing follows. */
  entries: number[];
  exits: number[];
  /** The step that each span belongs to, wrappers included. */
  stepOf: Map<string, number>;
}

/** Part of the graph made by one span and everything below it. */
interface Fragment {
  start: number;
  end: number;
  entries: number[];
  exits: number[];
  /** All the steps inside. */
  steps: number[];
}

type Usage = Pick<Step, "tokens" | "cost" | "unpriced">;

const isWrapper = (s: Span) => s.kind === "chain" || s.kind === "span";

export function buildSteps(roots: SpanNode[]): StepGraph {
  const steps: Step[] = [];
  const edges: [number, number][] = [];
  const stepOf = new Map<string, number>();
  const graphNodes = new Set<SpanNode>();
  const findGraphNodes = (list: SpanNode[]) => {
    for (const n of list) {
      if (n.span.kind === "chain" && isGraphNode(n.span)) graphNodes.add(n);
      findGraphNodes(n.children);
    }
  };
  findGraphNodes(roots);
  const hasGraphNode = (list: SpanNode[]): boolean => list.some((n) => graphNodes.has(n) || hasGraphNode(n.children));

  /** Links fragments that are siblings into one. */
  const join = (parts: Fragment[]): Fragment | undefined => {
    if (parts.length === 0) return undefined;
    const sorted = [...parts].sort((a, b) => a.start - b.start || a.end - b.end);
    const hasNext = new Set<Fragment>();
    const entries: number[] = [];
    sorted.forEach((b, i) => {
      const before = sorted.slice(0, i).filter((a) => a.end <= b.start);
      const lastStart = Math.max(...before.map((a) => a.start));
      // Keep only the direct predecessors: no other one fits between a and b.
      const direct = before.filter((a) => a.end > lastStart || a.start === lastStart);
      for (const a of direct) {
        hasNext.add(a);
        for (const from of a.exits) for (const to of b.entries) edges.push([from, to]);
      }
      if (direct.length === 0) entries.push(...b.entries);
    });
    return {
      start: sorted[0].start,
      end: Math.max(...sorted.map((p) => p.end)),
      entries,
      exits: sorted.filter((p) => !hasNext.has(p)).flatMap((p) => p.exits),
      steps: sorted.flatMap((p) => p.steps),
    };
  };

  const claim = (n: SpanNode, step: number) => {
    if (!stepOf.has(n.span.span_id)) stepOf.set(n.span.span_id, step);
    n.children.forEach((c) => claim(c, step));
  };

  const add = (step: Omit<Step, "key" | "error">, status = step.span.status): number =>
    steps.push({ ...step, key: JSON.stringify([step.scope, step.kind, step.name]), error: status === "error" }) - 1;

  /** A step that hides everything below it. */
  const leaf = (n: SpanNode, step: Omit<Step, "key" | "error" | "container" | keyof Usage>): Fragment => {
    const i = add({ ...step, ...usage(n), container: false }, n.span.status);
    claim(n, i);
    return { start: n.span.start_ns, end: n.span.end_ns, entries: [i], exits: [i], steps: [i] };
  };

  /** alone: the span is the only one at its level, up to the top or to its sub-agent. */
  const visit = (n: SpanNode, scope: string, alone: boolean): Fragment | undefined => {
    const s = n.span;
    const own = { span: s, name: stepName(s), kind: s.kind, scope, duration: s.end_ns - s.start_ns };
    const inner = innerSteps(n);
    let childScope = scope;
    let self: number | undefined;

    if (graphNodes.has(n)) {
      const sameCall = new Set(inner.map((c) => `${c.kind} ${c.name}`)).size <= 1;
      const hasTools = inner.some((c) => c.kind === "tool" || c.kind === "agent");
      if (sameCall && !hasTools && !hasGraphNode(n.children)) {
        // The user named this node: keep that name, with the kind of the call it wraps.
        const only = inner.length === 1 ? inner[0] : undefined;
        return leaf(n, only ? { ...own, span: only, kind: only.kind, duration: only.end_ns - only.start_ns } : { ...own, kind: inner[0]?.kind ?? "chain" });
      }
      // Not for a node that only runs tools: a tool is the same one wherever it is called from.
      if (inner.some((c) => c.kind !== "tool" && c.kind !== "agent")) childScope = s.name;
    } else if (s.kind !== "chain" && s.kind !== "span") {
      if (inner.length === 0) return leaf(n, own);
      // A sub-agent: a tool or an agent with steps inside is a node, followed by its steps. The agent
      // at the top is the trace itself, and an agent alone in its tool is that tool: not drawn twice.
      if (s.kind !== "agent" || !alone) {
        self = add({ ...own, tokens: 0, cost: 0, unpriced: 0, container: true });
        stepOf.set(s.span_id, self);
      }
      if (self !== undefined || scope) childScope = own.name;
    }

    const soleChild = n.children.length === 1 && (alone || self !== undefined);
    const below = join(n.children.map((c) => visit(c, childScope, soleChild)).filter((f) => f !== undefined));
    if (self === undefined) {
      // A wrapper around one step stands for it, so that selecting either shows the node.
      const first = below?.entries[0];
      if (first !== undefined && (below?.steps.length === 1 || (n.children.length === 1 && steps[first].container))) claim(n, first);
      return below && { ...below, start: s.start_ns, end: Math.max(s.end_ns, below.end) };
    }
    claim(n, self);
    for (const to of below?.entries ?? []) edges.push([self, to]);
    return {
      start: s.start_ns,
      end: Math.max(s.end_ns, below?.end ?? 0),
      entries: [self],
      exits: below?.exits ?? [self],
      steps: [self, ...(below?.steps ?? [])],
    };
  };

  const all = join(roots.map((r) => visit(r, "", roots.length === 1)).filter((f) => f !== undefined));
  return { steps, edges, entries: all?.entries ?? [], exits: all?.exits ?? [], stepOf };
}

const stepName = (s: Span) => (s.kind === "tool" ? (s.payload.tool?.name ?? s.name) : s.name);

/** The topmost calls below a span: LLM, tool, agent, retriever… */
function innerSteps(n: SpanNode): Span[] {
  return n.children.flatMap((c) => (isWrapper(c.span) ? innerSteps(c) : [c.span]));
}

const hasUsage = (s: Span) => s.tokens_in + s.tokens_out > 0 || s.cost !== undefined;

/** Tokens and cost of the LLM and embedding calls in a step. An LLM span
 * inside an LLM span with usage is the same call traced twice (LangChain's
 * instrumentation and the provider's): counted once, as on the server. */
function usage(n: SpanNode): Usage {
  const total = { tokens: 0, cost: 0, unpriced: 0 };
  const walk = (m: SpanNode, parent?: Span) => {
    const s = m.span;
    const dup = s.kind === "llm" && parent?.kind === "llm" && hasUsage(parent);
    if (!dup && !isWrapper(s) && s.kind !== "agent") {
      const tokens = s.tokens_in + s.tokens_out;
      total.tokens += tokens;
      total.cost += s.cost ?? 0;
      if (tokens > 0 && s.cost === undefined) total.unpriced++;
    }
    m.children.forEach((c) => walk(c, s));
  };
  walk(n);
  return total;
}

/**
 * Whether the span is a node of a LangGraph graph. Spans inside a node carry
 * the same metadata, so the name must match too.
 */
function isGraphNode(s: Span): boolean {
  const attrs = s.payload.attributes;
  let meta = attrs?.metadata;
  if (typeof meta === "string") {
    try {
      meta = JSON.parse(meta);
    } catch {
      return false;
    }
  }
  const node = meta && typeof meta === "object" ? (meta as Record<string, unknown>).langgraph_node : attrs?.["metadata.langgraph_node"];
  return typeof node === "string" && node === s.name;
}

/** A node as drawn: one step (expanded) or all the steps with the same key (aggregated). */
export interface GraphNode {
  id: string;
  /** Undefined for the start and end markers. */
  step?: Step;
  steps: Step[];
  duration: number;
  tokens: number;
  cost: number;
  unpriced: number;
  errors: number;
}

export interface GraphEdge {
  from: string;
  to: string;
  count: number;
}

export interface Graph {
  nodes: GraphNode[];
  edges: GraphEdge[];
}

export const START = "start";
export const END = "end";
const idOf = (g: StepGraph, i: number, aggregated: boolean) => (aggregated ? g.steps[i].key : String(i));

/** The drawn node that a span belongs to. */
export function nodeOfSpan(g: StepGraph, spanId: string | undefined, aggregated: boolean): string | undefined {
  const i = spanId === undefined ? undefined : g.stepOf.get(spanId);
  return i === undefined ? undefined : idOf(g, i, aggregated);
}

export function toGraph(g: StepGraph, aggregated: boolean): Graph {
  const marker = (id: string): GraphNode => ({ id, steps: [], duration: 0, tokens: 0, cost: 0, unpriced: 0, errors: 0 });
  const nodes = new Map<string, GraphNode>([[START, marker(START)]]);
  g.steps.forEach((s, i) => {
    const id = idOf(g, i, aggregated);
    const n = nodes.get(id) ?? { ...marker(id), step: s };
    n.steps.push(s);
    n.duration += s.duration;
    n.tokens += s.tokens;
    n.cost += s.cost;
    n.unpriced += s.unpriced;
    if (s.error) n.errors++;
    nodes.set(id, n);
  });
  nodes.set(END, marker(END));

  const edges = new Map<string, GraphEdge>();
  const link = (from: string, to: string) => {
    const k = JSON.stringify([from, to]);
    const e = edges.get(k) ?? { from, to, count: 0 };
    e.count++;
    edges.set(k, e);
  };
  g.entries.forEach((i) => link(START, idOf(g, i, aggregated)));
  g.edges.forEach(([a, b]) => link(idOf(g, a, aggregated), idOf(g, b, aggregated)));
  g.exits.forEach((i) => link(idOf(g, i, aggregated), END));
  return { nodes: [...nodes.values()], edges: [...edges.values()] };
}
