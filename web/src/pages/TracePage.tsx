import { useQuery } from "@tanstack/react-query";
import { AlertCircle, ArrowLeft, ChevronRight, FlaskConical, Loader2, MessagesSquare } from "lucide-react";
import { Fragment, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Panel, PanelGroup, PanelResizeHandle } from "react-resizable-panels";
import { Link, useLocation, useNavigate, useParams, useSearchParams } from "react-router";
import { CopyButton, KindIcon, Kbd } from "@/components/bits";
import { TopBar } from "@/components/Layout";
import { experimentPath } from "@/lib/experiments";
import { ScoreChips } from "@/components/ScoreChips";
import { SpanPanel } from "@/components/SpanPanel";
import { TraceGraph, useGraphMode } from "@/components/TraceGraph";
import { Tooltip } from "@/components/ui/tooltip";
import { ApiError, getTrace, type Score, type Span, type TraceSummary } from "@/lib/api";
import { kindStyle } from "@/lib/kinds";
import { useLiveInterval } from "@/lib/prefs";
import { buildTree, flatten, type SpanNode } from "@/lib/tree";
import { cn, formatAbsolute, formatCost, formatDuration, formatTokens } from "@/lib/utils";

export function TracePage() {
  const { id = "" } = useParams();
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const location = useLocation();
  const live = useLiveInterval();
  const query = useQuery({
    queryKey: ["trace", id],
    queryFn: () => getTrace(id),
    refetchInterval: live,
    retry: (n, err) => !(err instanceof ApiError && err.status === 404) && n < 2,
  });

  const service = params.get("service");
  const from = location.state as { from?: string; label?: string } | null;
  const backHref = from?.from ?? (service ? `/traces?service=${encodeURIComponent(service)}` : "/traces");
  const backLabel = from?.label ?? "Traces";

  const spans = query.data?.spans ?? [];
  const roots = useMemo(() => buildTree(spans), [spans]);
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const rows = useMemo(() => flatten(roots, collapsed), [roots, collapsed]);

  // Default selection: the span that raised the error, if any, else the root.
  const defaultSpan =
    spans.find((s) => s.status === "error" && s.payload.events?.some((e) => e.name === "exception")) ??
    spans.find((s) => s.status === "error" && !spans.some((c) => c.parent_id === s.span_id && c.status === "error")) ??
    rows[0]?.span;
  const selectedId = params.get("span") ?? defaultSpan?.span_id;
  const selected = spans.find((s) => s.span_id === selectedId) ?? defaultSpan;
  const select = (spanId: string) => {
    const next = new URLSearchParams(params);
    next.set("span", spanId);
    setParams(next, { replace: true, state: location.state });
  };
  // The view is in the URL, so that a link opens the same one.
  const graphView = params.get("view") === "graph";
  const [graphMode, setGraphMode] = useGraphMode();
  const setView = (view: string) => {
    const next = new URLSearchParams(params);
    if (view === "graph") next.set("view", view);
    else next.delete("view");
    setParams(next, { replace: true, state: location.state });
  };
  const toggle = (spanId: string, open?: boolean) =>
    setCollapsed((prev) => {
      const next = new Set(prev);
      const isOpen = !next.has(spanId);
      if (open ?? !isOpen) next.delete(spanId);
      else next.add(spanId);
      return next;
    });

  // Keyboard: j/k move, ←/→ collapse/expand, Esc back to the list.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || e.target instanceof HTMLInputElement) return;
      const i = rows.findIndex((r) => r.span.span_id === selected?.span_id);
      if (e.key === "Escape") navigate(backHref);
      else if ((e.key === "j" || e.key === "ArrowDown") && rows[i + 1]) select(rows[i + 1].span.span_id);
      else if ((e.key === "k" || e.key === "ArrowUp") && i > 0) select(rows[i - 1].span.span_id);
      else if (e.key === "ArrowLeft" && rows[i]?.children.length) toggle(rows[i].span.span_id, false);
      else if (e.key === "ArrowRight" && rows[i]?.children.length) toggle(rows[i].span.span_id, true);
      else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });

  const trace = query.data?.trace;
  return (
    <>
      <TopBar>
        {/* On a phone only the arrow stays, so the trace name keeps room. */}
        <Link to={backHref} aria-label={`Back to ${backLabel}`} className="inline-flex shrink-0 items-center gap-1.5 text-muted hover:text-foreground">
          <ArrowLeft className="size-3.5" />
          <span className="hidden sm:inline">{backLabel}</span>
        </Link>
        <ChevronRight className="hidden size-3.5 shrink-0 text-muted/60 sm:block" />
        {trace ? (
          <>
            <span className="shrink-0">
              <KindIcon kind={trace.root_kind} />
            </span>
            <span className="min-w-0 truncate font-semibold" title={trace.name}>
              {trace.name}
            </span>
          </>
        ) : (
          <span className="font-mono text-muted">{id.slice(0, 12)}…</span>
        )}
      </TopBar>
      {query.isPending ? (
        <div className="flex flex-1 items-center justify-center text-muted">
          <Loader2 className="size-5 animate-spin" />
        </div>
      ) : query.isError ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-2 text-[13px]">
          <span className={query.error instanceof ApiError && query.error.status === 404 ? "text-muted" : "text-danger"}>
            {query.error instanceof ApiError && query.error.status === 404 ? "Trace not found." : `Could not load trace: ${query.error.message}`}
          </span>
          <Link to={backHref} className="text-accent hover:underline">
            Back to traces
          </Link>
        </div>
      ) : (
        <>
          <Summary trace={query.data.trace} />
          <TraceScores scores={query.data.scores.filter((sc) => sc.scope === "trace")} service={service} />
          <LoopStrip spans={spans} selectedId={selected?.span_id} onSelect={select} />
          <PanelGroup direction="horizontal" autoSaveId="symod-trace-split" className="min-h-0 flex-1">
            <Panel defaultSize={50} minSize={28}>
              {graphView ? (
                <div className="flex h-full flex-col">
                  <div className="flex h-8 shrink-0 items-center justify-between gap-2 border-b bg-surface px-3 text-[11px]">
                    <ViewSwitch value="graph" onChange={setView} />
                    <Switch
                      label="Graph mode"
                      options={[
                        { value: "aggregated", label: "Aggregated", title: "One node per step, with its totals" },
                        { value: "expanded", label: "Expanded", title: "One node per call, in order" },
                      ]}
                      value={graphMode}
                      onChange={setGraphMode}
                    />
                  </div>
                  <div className="min-h-0 flex-1">
                    <TraceGraph roots={roots} mode={graphMode} selectedId={selected?.span_id} onSelect={select} />
                  </div>
                </div>
              ) : (
                <Timeline
                  rows={rows}
                  trace={query.data.trace}
                  selectedId={selected?.span_id}
                  collapsed={collapsed}
                  onSelect={select}
                  onToggle={toggle}
                  onView={setView}
                />
              )}
            </Panel>
            <PanelResizeHandle className="w-px bg-border transition-colors hover:bg-accent data-[resize-handle-state=drag]:bg-accent" />
            <Panel defaultSize={50} minSize={30}>
              {selected ? (
                <SpanPanel
                  span={selected}
                  trace={query.data.trace}
                  spans={spans}
                  scores={query.data.scores.filter((sc) => sc.scope === "span" && sc.span_id === selected.span_id)}
                />
              ) : null}
            </Panel>
          </PanelGroup>
        </>
      )}
    </>
  );
}

function Summary({ trace }: { trace: TraceSummary }) {
  const items: { label: string; value: ReactNode; title?: string }[] = [
    { label: "Duration", value: formatDuration(trace.end_ns - trace.start_ns) },
    { label: "Started", value: formatAbsolute(trace.start_ns) },
    { label: "Spans", value: trace.span_count },
    {
      label: "Tokens",
      value: trace.tokens_in || trace.tokens_out ? `${formatTokens(trace.tokens_in)} → ${formatTokens(trace.tokens_out)}` : "—",
      title: `${trace.tokens_in.toLocaleString()} in · ${trace.tokens_out.toLocaleString()} out`,
    },
    {
      label: "Cost",
      value: trace.cost
        ? `${formatCost(trace.cost)}${trace.unpriced ? "+" : ""}`
        : trace.unpriced
          ? "?"
          : trace.tokens_in || trace.tokens_out
            ? "$0"
            : "—",
      title: trace.unpriced ? `${trace.unpriced} span(s) have no price for their model (add it with SYMOD_PRICES)` : undefined,
    },
    { label: "Model", value: trace.model ? <span className="font-mono text-[12px]">{trace.model}</span> : "—" },
    { label: "Project", value: trace.service },
  ];
  return (
    <div className="flex shrink-0 flex-wrap items-center gap-x-6 gap-y-1 border-b bg-surface/60 px-4 py-2 text-[12px]">
      {trace.status === "error" && (
        <span className="inline-flex items-center gap-1 font-medium text-danger">
          <AlertCircle className="size-3.5" />
          Error
        </span>
      )}
      {items.map((it) => (
        <span key={it.label} className="inline-flex items-baseline gap-1.5" title={it.title}>
          <span className="text-muted">{it.label}</span>
          <span className="tabular">{it.value}</span>
        </span>
      ))}
      {trace.session_id && (
        <Tooltip content="Open the session">
          <Link
            to={`/sessions/${encodeURIComponent(trace.session_id)}`}
            className="inline-flex items-center gap-1.5 rounded hover:text-accent hover:underline"
          >
            <MessagesSquare className="size-3.5 text-muted" />
            <span className="font-mono">{trace.session_id}</span>
          </Link>
        </Tooltip>
      )}
      {trace.experiment_id && (
        <Tooltip content={trace.item ? `Item ${trace.item} of this experiment` : "Open the experiment"}>
          <Link
            to={experimentPath(trace.experiment_id)}
            className="inline-flex min-w-0 items-center gap-1.5 rounded hover:text-accent hover:underline"
          >
            <FlaskConical className="size-3.5 shrink-0 text-muted" />
            <span className="truncate font-mono">{trace.experiment_name || trace.experiment_id}</span>
            {trace.item && <span className="shrink-0 font-mono text-muted">· {trace.item}</span>}
          </Link>
        </Tooltip>
      )}
      <span className="ml-auto inline-flex items-center gap-1 font-mono text-muted" title={trace.trace_id}>
        {trace.trace_id.slice(0, 12)}…
        <CopyButton text={trace.trace_id} className="size-5" label="Copy trace ID" />
      </span>
    </div>
  );
}

function TraceScores({ scores, service }: { scores: Score[]; service: string | null }) {
  if (scores.length === 0) return null;
  return (
    <div className="flex shrink-0 items-center gap-2 border-b px-4 py-1.5">
      <span className="mr-1 text-[11px] font-semibold tracking-wide text-muted uppercase">Scores</span>
      <ScoreChips scores={scores} service={service} />
    </div>
  );
}

/**
 * The agent loop at a glance: LLM and tool spans in time order
 * (LLM → tools → LLM …). Tools that ran in parallel are stacked in one step.
 */
function LoopStrip({ spans, selectedId, onSelect }: { spans: Span[]; selectedId?: string; onSelect: (id: string) => void }) {
  const steps = useMemo(() => {
    const loop = spans.filter((s) => s.kind === "llm" || s.kind === "tool").sort((a, b) => a.start_ns - b.start_ns);
    const out: Span[][] = [];
    for (const s of loop) {
      const last = out[out.length - 1];
      const parallel = last && s.kind === "tool" && last[0].kind === "tool" && s.start_ns < Math.max(...last.map((x) => x.end_ns));
      if (parallel) last.push(s);
      else out.push([s]);
    }
    return out;
  }, [spans]);
  if (steps.length === 0) return null;
  return (
    <div className="flex shrink-0 items-center gap-1 overflow-x-auto border-b px-4 py-2">
      <span className="mr-2 text-[11px] font-semibold tracking-wide text-muted uppercase">Loop</span>
      {steps.map((group, i) => (
        <Fragment key={group[0].span_id}>
          {i > 0 && <ChevronRight className="size-3.5 shrink-0 text-muted/60" />}
          <div className="flex flex-col gap-0.5">
            {group.map((s) => {
              const k = kindStyle(s.kind);
              const Icon = k.icon;
              return (
                <button
                  key={s.span_id}
                  onClick={() => onSelect(s.span_id)}
                  className={cn(
                    "inline-flex h-6 cursor-pointer items-center gap-1.5 rounded-md border px-2 text-[12px] whitespace-nowrap transition-colors",
                    s.span_id === selectedId ? "border-accent bg-accent-soft" : "hover:bg-surface-2",
                    s.status === "error" && "border-danger/50 text-danger",
                  )}
                >
                  <Icon className={cn("size-3", k.text)} strokeWidth={2.25} />
                  <span className={cn(s.kind === "tool" && "font-mono")}>{s.kind === "tool" ? (s.payload.tool?.name ?? s.name) : s.name}</span>
                  <span className="text-muted tabular">{formatDuration(s.end_ns - s.start_ns)}</span>
                </button>
              );
            })}
          </div>
        </Fragment>
      ))}
    </div>
  );
}

function Switch<T extends string>({
  label,
  options,
  value,
  onChange,
}: {
  label: string;
  options: { value: T; label: string; title?: string }[];
  value: T;
  onChange: (v: T) => void;
}) {
  return (
    <div role="group" aria-label={label} className="flex items-center gap-0.5">
      {options.map((o) => (
        <button
          key={o.value}
          title={o.title}
          aria-pressed={o.value === value}
          onClick={() => onChange(o.value)}
          className={cn(
            "h-6 cursor-pointer rounded px-2 font-medium",
            o.value === value ? "bg-surface-2 text-foreground" : "text-muted hover:text-foreground",
          )}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

const ViewSwitch = ({ value, onChange }: { value: "timeline" | "graph"; onChange: (v: string) => void }) => (
  <Switch
    label="View"
    options={[
      { value: "timeline", label: "Timeline" },
      { value: "graph", label: "Graph" },
    ]}
    value={value}
    onChange={onChange}
  />
);

function Timeline({
  rows,
  trace,
  selectedId,
  collapsed,
  onSelect,
  onToggle,
  onView,
}: {
  rows: SpanNode[];
  trace: TraceSummary;
  selectedId?: string;
  collapsed: Set<string>;
  onSelect: (id: string) => void;
  onToggle: (id: string) => void;
  onView: (view: string) => void;
}) {
  const total = Math.max(1, trace.end_ns - trace.start_ns);
  const listRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    listRef.current?.querySelector(`[data-span="${selectedId}"]`)?.scrollIntoView({ block: "nearest" });
  }, [selectedId]);

  const ticks = [0, 0.25, 0.5, 0.75, 1];
  return (
    <div className="flex h-full flex-col">
      <div className="grid h-8 shrink-0 grid-cols-[minmax(180px,44%)_1fr] items-center border-b bg-surface text-[11px] text-muted">
        <div className="flex items-center gap-2 px-3">
          <ViewSwitch value="timeline" onChange={onView} />
          <span className="hidden items-center gap-1 2xl:inline-flex">
            <Kbd>j</Kbd>
            <Kbd>k</Kbd>
            <Kbd>←</Kbd>
            <Kbd>→</Kbd>
            <Kbd>esc</Kbd>
          </span>
        </div>
        <div className="relative mr-14 ml-2 h-full">
          {ticks.map((t) => (
            <span
              key={t}
              className="absolute top-1/2 tabular"
              style={{ left: `${t * 100}%`, transform: `translate(${t === 0 ? 0 : t === 1 ? -100 : -50}%, -50%)` }}
            >
              {formatDuration(total * t)}
            </span>
          ))}
        </div>
      </div>
      <div ref={listRef} className="relative min-h-0 flex-1 overflow-auto" role="tree" aria-label="Spans">
        {rows.map((n) => (
          <TimelineRow
            key={n.span.span_id}
            node={n}
            traceStart={trace.start_ns}
            total={total}
            selected={n.span.span_id === selectedId}
            collapsed={collapsed.has(n.span.span_id)}
            onSelect={onSelect}
            onToggle={onToggle}
          />
        ))}
      </div>
    </div>
  );
}

function TimelineRow({
  node,
  traceStart,
  total,
  selected,
  collapsed,
  onSelect,
  onToggle,
}: {
  node: SpanNode;
  traceStart: number;
  total: number;
  selected: boolean;
  collapsed: boolean;
  onSelect: (id: string) => void;
  onToggle: (id: string) => void;
}) {
  const s = node.span;
  const k = kindStyle(s.kind);
  const dur = s.end_ns - s.start_ns;
  const left = ((s.start_ns - traceStart) / total) * 100;
  const width = Math.max((dur / total) * 100, 0.4);
  const isError = s.status === "error";
  const label = s.kind === "tool" ? (s.payload.tool?.name ?? s.name) : s.name;

  return (
    <div
      data-span={s.span_id}
      role="treeitem"
      aria-selected={selected}
      aria-expanded={node.children.length ? !collapsed : undefined}
      onClick={() => onSelect(s.span_id)}
      className={cn(
        "group grid h-8 cursor-pointer grid-cols-[minmax(180px,44%)_1fr] items-center border-b border-border/40 text-[13px]",
        selected ? "bg-accent-soft shadow-[inset_2px_0_0_var(--accent)]" : "hover:bg-surface-2/60",
      )}
    >
      <div className="flex min-w-0 items-center gap-1.5 pr-2" style={{ paddingLeft: 8 + node.depth * 16 }}>
        {node.children.length > 0 ? (
          <button
            onClick={(e) => {
              e.stopPropagation();
              onToggle(s.span_id);
            }}
            className="flex size-4 shrink-0 cursor-pointer items-center justify-center rounded text-muted hover:bg-surface-2 hover:text-foreground"
            aria-label={collapsed ? "Expand" : "Collapse"}
          >
            <ChevronRight className={cn("size-3.5 transition-transform", !collapsed && "rotate-90")} />
          </button>
        ) : (
          <span className="size-4 shrink-0" />
        )}
        <KindIcon kind={s.kind} />
        <span className={cn("truncate", s.kind === "tool" && "font-mono text-[12px]", isError && "text-danger")}>{label}</span>
        {isError && <AlertCircle className="size-3.5 shrink-0 text-danger" />}
        {collapsed && <span className="shrink-0 rounded bg-surface-2 px-1 text-[10px] text-muted">+{countDescendants(node)}</span>}
        {s.kind === "llm" && (s.tokens_in > 0 || s.tokens_out > 0) && (
          <span className="ml-auto shrink-0 pl-2 text-[11px] text-muted tabular">{formatTokens(s.tokens_in + s.tokens_out)} tok</span>
        )}
      </div>
      <div className="relative mr-14 ml-2 h-full">
        <Tooltip content={`${k.label} · ${formatDuration(dur)} · starts at +${formatDuration(s.start_ns - traceStart)}`}>
          <div
            className={cn("absolute top-1/2 h-3 -translate-y-1/2 rounded-sm", isError ? "bg-danger" : k.bg, !selected && "opacity-85")}
            style={{ left: `${left}%`, width: `${width}%` }}
          />
        </Tooltip>
        <span
          className="absolute top-1/2 -translate-y-1/2 pl-1.5 text-[11px] whitespace-nowrap text-muted tabular"
          style={{ left: `${Math.min(left + width, 100)}%` }}
        >
          {formatDuration(dur)}
        </span>
      </div>
    </div>
  );
}

function countDescendants(n: SpanNode): number {
  return n.children.reduce((c, ch) => c + 1 + countDescendants(ch), 0);
}

