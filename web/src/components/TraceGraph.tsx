// The trace as a graph of steps. Aggregated: one node per tool, model or graph
// node, with its totals, loops drawn as loops. Expanded: one node per call.
import { AlertCircle, CircleCheck, Maximize, Minus, Play, Plus } from "lucide-react";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { KindIcon } from "@/components/bits";
import { buildSteps, END, nodeOfSpan, START, toGraph, type GraphNode } from "@/lib/graph";
import { kindStyle } from "@/lib/kinds";
import { layoutGraph } from "@/lib/layout";
import type { SpanNode } from "@/lib/tree";
import { cn, formatCost, formatDuration, formatTokens } from "@/lib/utils";

export type GraphMode = "aggregated" | "expanded";

const MODE_KEY = "symod-graph-mode";

/** The mode is remembered from one trace to the next. */
export function useGraphMode(): [GraphMode, (m: GraphMode) => void] {
  const [mode, setMode] = useState<GraphMode>(() => (localStorage.getItem(MODE_KEY) === "expanded" ? "expanded" : "aggregated"));
  return [
    mode,
    (m) => {
      localStorage.setItem(MODE_KEY, m);
      setMode(m);
    },
  ];
}

/** Past this many calls the expanded graph is slow and unreadable. */
const EXPANDED_MAX = 300;
const NODE_W = 212;
const ZOOMS = [0.25, 0.4, 0.55, 0.7, 0.85, 1, 1.25, 1.5];

export function TraceGraph({
  roots,
  mode,
  selectedId,
  onSelect,
}: {
  roots: SpanNode[];
  mode: GraphMode;
  selectedId?: string;
  onSelect: (spanId: string) => void;
}) {
  const steps = useMemo(() => buildSteps(roots), [roots]);
  const tooMany = mode === "expanded" && steps.steps.length > EXPANDED_MAX;
  const aggregated = mode === "aggregated" || tooMany;
  const graph = useMemo(() => toGraph(steps, aggregated), [steps, aggregated]);
  const layout = useMemo(
    () =>
      layoutGraph(
        graph.nodes.map((n) => ({ id: n.id, w: n.step ? NODE_W : 72, h: !n.step ? 26 : n.step.scope ? 66 : 52 })),
        graph.edges,
        END,
      ),
    [graph],
  );

  const current = nodeOfSpan(steps, selectedId, aggregated);
  const currentNode = graph.nodes.find((n) => n.id === current);
  // Sub-agents contain other steps: counting them too would count that time twice.
  const timed = graph.nodes.filter((n) => n.step && !n.step.container);
  const totalTime = timed.reduce((t, n) => t + n.duration, 0);
  const slowest = timed.length > 1 ? timed.reduce((a, b) => (b.duration > a.duration ? b : a)) : undefined;

  // Zoom: undefined fits the width, without shrinking past what stays readable.
  const boxRef = useRef<HTMLDivElement>(null);
  const [box, setBox] = useState(0);
  const [zoom, setZoom] = useState<number>();
  useLayoutEffect(() => {
    const el = boxRef.current;
    if (!el) return;
    const observer = new ResizeObserver(() => setBox(el.clientWidth));
    observer.observe(el);
    setBox(el.clientWidth);
    return () => observer.disconnect();
  }, []);
  const scale = zoom ?? Math.min(1, Math.max(0.55, box / layout.width));
  const width = layout.width * scale;

  useEffect(() => {
    if (current !== undefined) boxRef.current?.querySelector("[data-current=true]")?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [current, aggregated]);

  if (steps.steps.length === 0) {
    return (
      <div className="flex h-full items-center justify-center p-6 text-center text-[13px] text-muted">
        No graph: this trace has no LLM call, tool call or other agent step.
      </div>
    );
  }

  return (
    <div className="flex h-full flex-col">
      {tooMany && (
        <p className="shrink-0 border-b px-3 py-1.5 text-[12px] text-muted">
          {steps.steps.length} steps are too many to draw one by one (max {EXPANDED_MAX}): showing the aggregated graph.
        </p>
      )}
      <div className="relative min-h-0 flex-1">
        <div ref={boxRef} className="h-full overflow-auto">
          <div className="relative" style={{ width, height: layout.height * scale, marginLeft: Math.max(0, (box - width) / 2) }}>
            <div className="absolute top-0 left-0 origin-top-left" style={{ width: layout.width, height: layout.height, transform: `scale(${scale})` }}>
              <svg width={layout.width} height={layout.height} className="absolute inset-0" aria-hidden>
                <defs>
                  {["arrow", "arrow-on"].map((id) => (
                    <marker key={id} id={id} viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto-start-reverse">
                      <path d="M0,0.5 L8,4 L0,7.5 z" className={id === "arrow" ? "fill-kind-other" : "fill-accent"} />
                    </marker>
                  ))}
                </defs>
                {layout.edges.map((e) => {
                  const on = current !== undefined && (e.from === current || e.to === current);
                  return (
                    <path
                      key={`${e.from} ${e.to}`}
                      d={e.path}
                      fill="none"
                      strokeWidth={1.5}
                      className={on ? "stroke-accent" : "stroke-kind-other/60"}
                      markerEnd={`url(#${on ? "arrow-on" : "arrow"})`}
                    />
                  );
                })}
              </svg>
              {aggregated &&
                layout.edges.map((e, i) =>
                  graph.edges[i].count > 1 ? (
                    <span
                      key={`${e.from} ${e.to}`}
                      title={`Taken ${graph.edges[i].count} times`}
                      className="absolute -translate-x-1/2 -translate-y-1/2 rounded bg-background px-1 text-[11px] text-muted tabular"
                      style={{ left: e.label.x, top: e.label.y }}
                    >
                      ×{graph.edges[i].count}
                    </span>
                  ) : null,
                )}
              {graph.nodes.map((n) => {
                const at = layout.nodes.get(n.id)!;
                if (!n.step) return <Marker key={n.id} id={n.id} x={at.x} y={at.y} />;
                return (
                  <NodeCard
                    key={n.id}
                    node={n}
                    x={at.x}
                    y={at.y}
                    share={n.step.container || !totalTime ? undefined : n.duration / totalTime}
                    slowest={n === slowest}
                    current={n.id === current}
                    onClick={() => n.id !== current && onSelect(n.step!.span.span_id)}
                  />
                );
              })}
            </div>
          </div>
        </div>
        <div className="absolute right-3 bottom-3 flex items-center rounded-md border bg-background shadow-sm">
          <ZoomButton label="Zoom out" onClick={() => setZoom(ZOOMS.findLast((z) => z < scale - 0.01) ?? ZOOMS[0])} icon={Minus} />
          <ZoomButton label="Fit to width" onClick={() => setZoom(undefined)} icon={Maximize} />
          <ZoomButton label="Zoom in" onClick={() => setZoom(ZOOMS.find((z) => z > scale + 0.01) ?? ZOOMS[ZOOMS.length - 1])} icon={Plus} />
        </div>
      </div>
      {currentNode && currentNode.steps.length > 1 && (
        <Calls node={currentNode} selected={selectedId === undefined ? undefined : steps.steps[steps.stepOf.get(selectedId)!]?.span.span_id} onSelect={onSelect} />
      )}
    </div>
  );
}

function ZoomButton({ label, onClick, icon: Icon }: { label: string; onClick: () => void; icon: typeof Plus }) {
  return (
    <button onClick={onClick} aria-label={label} title={label} className="flex size-7 cursor-pointer items-center justify-center text-muted hover:text-foreground">
      <Icon className="size-3.5" />
    </button>
  );
}

function Marker({ id, x, y }: { id: string; x: number; y: number }) {
  const Icon = id === START ? Play : CircleCheck;
  return (
    <span
      className="absolute inline-flex h-[26px] w-[72px] items-center justify-center gap-1.5 rounded-full border bg-surface text-[12px] text-muted"
      style={{ left: x, top: y }}
    >
      <Icon className="size-3" />
      {id === START ? "Start" : "End"}
    </span>
  );
}

function NodeCard({
  node,
  x,
  y,
  share,
  slowest,
  current,
  onClick,
}: {
  node: GraphNode;
  x: number;
  y: number;
  /** Part of the time of all steps, from 0 to 1. */
  share?: number;
  slowest: boolean;
  current: boolean;
  onClick: () => void;
}) {
  const step = node.step!;
  const n = node.steps.length;
  const k = kindStyle(step.kind);
  const cost = node.cost ? `${formatCost(node.cost)}${node.unpriced ? "+" : ""}` : undefined;
  const title = [
    `${k.label}: ${step.name}${step.scope ? ` (in ${step.scope})` : ""}`,
    n > 1 ? `${n} calls, ${formatDuration(node.duration)} in total, ${formatDuration(node.duration / n)} on average` : formatDuration(node.duration),
    share !== undefined && `${Math.round(share * 100)}% of the time of all steps`,
    step.container && "Includes the steps it runs",
    node.tokens > 0 && `${node.tokens.toLocaleString()} tokens`,
    cost,
    node.unpriced > 0 && `${node.unpriced} call(s) without a price`,
    node.errors > 0 && `${node.errors} failed`,
  ]
    .filter(Boolean)
    .join("\n");
  return (
    <button
      data-current={current}
      aria-pressed={current}
      title={title}
      onClick={onClick}
      className={cn(
        "absolute flex cursor-pointer scroll-m-4 flex-col justify-center gap-0.5 overflow-hidden rounded-lg border bg-surface px-2.5 text-left transition-colors hover:bg-surface-2",
        node.errors > 0 && "border-danger/60",
        current && "border-accent ring-1 ring-accent",
      )}
      style={{ left: x, top: y, width: NODE_W, height: step.scope ? 66 : 52 }}
    >
      {step.scope && <span className="w-full truncate text-[10px] leading-3 text-muted">in {step.scope}</span>}
      <span className="flex w-full items-center gap-1.5 text-[13px]">
        <KindIcon kind={step.kind} />
        <span className={cn("truncate font-medium", step.kind === "tool" && "font-mono text-[12px]")}>{step.name}</span>
        {n > 1 && <span className="shrink-0 text-[12px] text-muted tabular">×{n}</span>}
        {slowest && <span className="ml-auto shrink-0 rounded bg-surface-2 px-1 text-[10px] font-medium">slowest</span>}
        {node.errors > 0 && (
          <span className="ml-auto inline-flex shrink-0 items-center gap-1 text-[11px] font-medium text-danger">
            <AlertCircle className="size-3" />
            {n > 1 ? `${node.errors} failed` : "failed"}
          </span>
        )}
      </span>
      <span className="w-full truncate text-[11px] text-muted tabular">
        {[formatDuration(node.duration), node.tokens > 0 && `${formatTokens(node.tokens)} tok`, cost].filter(Boolean).join(" · ")}
      </span>
      {share !== undefined && (
        <span className={cn("absolute bottom-0 left-0 h-[3px]", k.bg)} style={{ width: `${Math.max(1, share * 100)}%` }} />
      )}
    </button>
  );
}

/** The calls behind the selected node, to open any of them. */
function Calls({ node, selected, onSelect }: { node: GraphNode; selected?: string; onSelect: (id: string) => void }) {
  return (
    <div className="flex max-h-28 shrink-0 flex-wrap items-center gap-1 overflow-y-auto border-t bg-surface/60 px-3 py-2 text-[12px]">
      <span className="mr-1 text-muted">Calls</span>
      {node.steps.map((s, i) => (
        <button
          key={s.span.span_id}
          onClick={() => onSelect(s.span.span_id)}
          aria-pressed={s.span.span_id === selected}
          className={cn(
            "inline-flex h-6 cursor-pointer items-center gap-1.5 rounded-md border px-2 tabular hover:bg-surface-2",
            s.error && "border-danger/50 text-danger",
            s.span.span_id === selected && "border-accent bg-accent-soft",
          )}
        >
          {s.error && <AlertCircle className="size-3" />}
          {i + 1}
          <span className="text-muted">{formatDuration(s.duration)}</span>
        </button>
      ))}
    </div>
  );
}
