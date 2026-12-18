import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { AlertCircle, ArrowDown, ArrowDownRight, ArrowLeft, ArrowUp, ArrowUpRight, ChevronRight, FlaskConical, Loader2 } from "lucide-react";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router";
import { CostText, StatusCell } from "@/components/bits";
import { Card, Empty, nameCell, tableCls, td, th } from "@/components/dash";
import { Code } from "@/components/EmptyState";
import { TopBar } from "@/components/Layout";
import { ScoreChips } from "@/components/ScoreChips";
import { Button } from "@/components/ui/button";
import { Tooltip } from "@/components/ui/tooltip";
import {
  ApiError,
  compareExperiments,
  getExperiment,
  listExperiments,
  type ExperimentItem,
  type ExperimentSummary,
  type ItemScoreSummary,
  type Score,
  type ScoreDirection,
  type TraceSummary,
} from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { better, experimentPath, experimentTraces, scoreNames, scoreNumber, summaryText } from "@/lib/experiments";
import { useLiveInterval } from "@/lib/prefs";
import { formatNumber, formatValue } from "@/lib/scores";
import { cn, formatAbsolute, formatCost, formatDuration, formatRelative } from "@/lib/utils";
import { DirectionSelect, Labels, Stat, TraceLink } from "./ScoresPage";

/** Re-renders every 15 s so relative times stay current. */
function useNow() {
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 15_000);
    return () => clearInterval(id);
  }, []);
  return now;
}

// ---------------------------------------------------------------- the list

export function ExperimentsPage() {
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const service = params.get("service") ?? "";
  const query = useInfiniteQuery({
    queryKey: ["experiments", service],
    queryFn: ({ pageParam }) => listExperiments({ service, cursor: pageParam }),
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor || undefined,
    refetchInterval: useLiveInterval(10_000),
  });
  const exps = useMemo(() => query.data?.pages.flatMap((p) => p.experiments) ?? [], [query.data]);
  const now = useNow();

  // Two ticked experiments are compared; a third tick replaces the first.
  const [selected, setSelected] = useState<string[]>([]);
  const toggle = (name: string) => setSelected((s) => (s.includes(name) ? s.filter((n) => n !== name) : [...s, name].slice(-2)));
  const compare = () => {
    // The older one is the baseline (A).
    const [a, b] = selected.map((n) => exps.find((e) => e.name === n)!).sort((x, y) => x.last_ns - y.last_ns);
    const q = new URLSearchParams({ a: a.name, b: b.name });
    if (service) q.set("service", service);
    navigate(`/experiments/compare?${q}`);
  };

  const itemCols = useMemo(() => {
    const names = new Set<string>();
    for (const e of exps) for (const s of e.item_scores) names.add(s.name);
    return [...names].sort();
  }, [exps]);
  const hasOwnScores = exps.some((e) => e.scores.length > 0);

  return (
    <>
      <TopBar>
        <h1 className="font-semibold">Experiments</h1>
        <span className="hidden text-[12px] text-muted lg:inline">Traces grouped by symod.experiment.name, most recent first</span>
        {exps.length > 0 && (
          <div className="ml-auto flex items-center gap-2">
            <span className="hidden text-[12px] text-muted md:inline">{selected.length < 2 ? "Tick two to compare" : null}</span>
            <Button variant={selected.length === 2 ? "primary" : "outline"} disabled={selected.length !== 2} onClick={compare}>
              Compare{selected.length > 0 && ` (${selected.length})`}
            </Button>
          </div>
        )}
      </TopBar>
      {query.isPending ? (
        <div className="flex flex-1 items-center justify-center text-muted">
          <Loader2 className="size-5 animate-spin" />
        </div>
      ) : query.isError ? (
        <div className="flex flex-1 items-center justify-center text-[13px] text-danger">Could not load experiments: {query.error.message}</div>
      ) : exps.length === 0 ? (
        service ? (
          <div className="p-10 text-center text-[13px] text-muted">No experiments in this project.</div>
        ) : (
          <NoExperiments />
        )
      ) : (
        <div className="min-h-0 flex-1 overflow-auto">
          <table className="min-w-full border-collapse text-[13px] whitespace-nowrap">
            <thead className="sticky top-0 z-10 bg-surface">
              <tr className="border-b text-[11px] font-semibold tracking-wide text-muted uppercase">
                <th className="h-8 w-8 px-3" aria-label="Select" />
                <th className="h-8 px-3 text-left">Experiment</th>
                {!service && <th className="px-3 text-left">Project</th>}
                <th className="px-3 text-right">Items</th>
                <th className="px-3 text-left">Started</th>
                <th className="px-3 text-right">Duration</th>
                <th className="px-3 text-left">Errors</th>
                <th className="px-3 text-right">Cost</th>
                <th className="px-3 text-right">p95</th>
                {hasOwnScores && <th className="px-3 text-left">Experiment scores</th>}
                {itemCols.map((n) => (
                  <th key={n} className="px-3 text-right font-mono normal-case">
                    <Tooltip content="Item scores: the average, the share of true, or the most frequent label">
                      <span>{n}</span>
                    </Tooltip>
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {exps.map((e) => (
                <tr
                  key={e.name}
                  onClick={() => navigate(experimentPath(e.name, service))}
                  className={cn("h-9 cursor-pointer border-b border-border/60 hover:bg-surface-2/60", selected.includes(e.name) && "bg-accent-soft/40")}
                >
                  <td className="px-3" onClick={(ev) => ev.stopPropagation()}>
                    <input
                      type="checkbox"
                      aria-label={`Select ${e.name} to compare`}
                      checked={selected.includes(e.name)}
                      onChange={() => toggle(e.name)}
                      className="size-3.5 cursor-pointer accent-[var(--accent)]"
                    />
                  </td>
                  <td className="max-w-80 truncate px-3 font-mono text-[12px]" title={e.name}>
                    <span className="inline-flex min-w-0 items-center gap-2">
                      <FlaskConical className="size-3.5 shrink-0 text-muted" />
                      <span className="truncate">{e.name}</span>
                    </span>
                  </td>
                  {!service && <td className="max-w-40 truncate px-3 text-muted">{e.service}</td>}
                  <td className="px-3 text-right tabular">{e.items.toLocaleString()}</td>
                  <td className="px-3">
                    <Tooltip content={formatAbsolute(e.first_ns)}>
                      <span className="text-muted tabular">{formatRelative(e.first_ns, now)}</span>
                    </Tooltip>
                  </td>
                  <td className="px-3 text-right tabular">{formatDuration(e.end_ns - e.first_ns)}</td>
                  <td className="px-3">
                    <Errors n={e.errors} />
                  </td>
                  <td className="px-3 text-right">
                    <CostText cost={e.cost} unpriced={e.unpriced} hasTokens={e.tokens_in + e.tokens_out > 0} />
                  </td>
                  <td className="px-3 text-right tabular">{formatDuration(e.p95_ns)}</td>
                  {hasOwnScores && (
                    <td className="px-3" onClick={(ev) => ev.stopPropagation()}>
                      <ScoreChips scores={e.scores} link={false} className="flex-nowrap" />
                    </td>
                  )}
                  {itemCols.map((n) => {
                    const s = e.item_scores.find((x) => x.name === n);
                    return (
                      <td key={n} className="px-3 text-right tabular">
                        {s ? <span title={`${s.count} scored items`}>{summaryText(s)}</span> : <span className="text-muted">—</span>}
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
          {query.hasNextPage && (
            <div className="flex justify-center p-4">
              <Button onClick={() => query.fetchNextPage()} disabled={query.isFetchingNextPage}>
                {query.isFetchingNextPage && <Loader2 className="animate-spin" />}
                Load more
              </Button>
            </div>
          )}
        </div>
      )}
    </>
  );
}

function Errors({ n }: { n: number }) {
  if (n === 0) return <span className="text-muted">—</span>;
  return (
    <span className="inline-flex items-center gap-1 font-medium text-danger tabular">
      <AlertCircle className="size-3.5" />
      {n}
    </span>
  );
}

function NoExperiments() {
  const origin = window.location.origin;
  const authOn = !!useAuth().data?.enabled;
  const code = `from opentelemetry import trace
import requests

tracer = trace.get_tracer("experiments")
experiment = "prompt-v2-2026-12-18"

for item in dataset:
    # One trace per item: its root span carries the two attributes.
    with tracer.start_as_current_span("item") as span:
        span.set_attribute("symod.experiment.name", experiment)
        span.set_attribute("symod.experiment.item.id", item["id"])
        output = agent.invoke(item["input"])
        trace_id = format(span.get_span_context().trace_id, "032x")

    # Score the item's trace with your own check.
    requests.post(
        "${origin}/v1/scores",${authOn ? `
        headers={"Authorization": "Bearer <your API key>"},` : ""}
        json={"trace_id": trace_id, "name": "correct", "value": output == item["expected"]},
    )`;
  return (
    <div className="flex flex-1 items-start justify-center overflow-auto p-8">
      <div className="w-full max-w-2xl pt-6">
        <div className="mb-5 flex items-center gap-3">
          <span className="flex size-10 items-center justify-center rounded-xl bg-accent-soft text-accent">
            <FlaskConical className="size-5" />
          </span>
          <div>
            <h1 className="text-lg font-semibold">No experiments yet</h1>
            <p className="text-[13px] text-muted">
              An experiment is one pass of your dataset through your agent. Run it with your traces sent to Symod, and tag each item's trace.
            </p>
          </div>
        </div>
        <div className="overflow-hidden rounded-lg border">
          <Code text={code} />
        </div>
        <ul className="mt-4 flex list-disc flex-col gap-1.5 pl-5 text-[13px] text-muted">
          <li>Keep item IDs the same from one experiment to the next: the comparison matches items by ID.</li>
          <li>
            A score for the whole experiment (an F1, a pass rate) goes to the same endpoint with{" "}
            <code className="font-mono text-foreground">{`"experiment": experiment`}</code> instead of <code className="font-mono text-foreground">trace_id</code>.
          </li>
          <li>Run an item again under the same experiment and the latest trace counts; every run counts in cost and errors.</li>
        </ul>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- one experiment

function Back({ service }: { service: string | null }) {
  return (
    <>
      <Link to={`/experiments${service ? `?service=${encodeURIComponent(service)}` : ""}`} className="inline-flex shrink-0 items-center gap-1.5 text-muted hover:text-foreground">
        <ArrowLeft className="size-3.5" />
        <span className="hidden md:inline">Experiments</span>
      </Link>
      <ChevronRight className="hidden size-3.5 shrink-0 text-muted/60 md:block" />
    </>
  );
}

const notFound = (err: unknown) => err instanceof ApiError && err.status === 404;

export function ExperimentPage() {
  const name = useParams()["*"] ?? "";
  const [params] = useSearchParams();
  const service = params.get("service");
  const { data, error } = useQuery({
    queryKey: ["experiment", name],
    queryFn: () => getExperiment(name),
    refetchInterval: useLiveInterval(10_000),
    retry: (n, err) => !notFound(err) && n < 2,
  });
  return (
    <>
      <TopBar>
        <Back service={service} />
        <span className="min-w-16 truncate font-mono font-semibold" title={name}>
          {name}
        </span>
        <span className="ml-auto shrink-0 text-[12px]">
          <TraceLink to={experimentTraces(name)}>All traces</TraceLink>
        </span>
      </TopBar>
      <div className="min-h-0 flex-1 overflow-auto">
        {error ? (
          <div className="p-6 text-[13px] text-muted">{notFound(error) ? "No trace has this experiment name." : `Could not load the experiment: ${error.message}`}</div>
        ) : !data ? (
          <div className="p-6 text-[13px] text-muted">Loading…</div>
        ) : (
          <div className="mx-auto flex max-w-[1600px] flex-col gap-4 p-4">
            <Totals e={data.experiment} />
            {data.experiment.scores.length > 0 && (
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-[11px] font-semibold tracking-wide text-muted uppercase">Experiment scores</span>
                <ScoreChips scores={data.experiment.scores} link={false} />
              </div>
            )}
            {data.experiment.item_scores.length > 0 && <ItemScores scores={data.experiment.item_scores} />}
            <ItemsCard items={data.items} total={data.experiment.items} name={name} />
            {data.unassigned_count > 0 && <Unassigned traces={data.unassigned} count={data.unassigned_count} name={name} />}
          </div>
        )}
      </div>
    </>
  );
}

function Totals({ e }: { e: ExperimentSummary }) {
  const now = useNow();
  const retries = e.traces - e.items;
  return (
    <div className="flex flex-wrap items-center gap-x-6 gap-y-2 rounded-lg border bg-background px-4 py-3 text-[13px]">
      <Stat label="Project">{e.service}</Stat>
      <Stat label="Items">{e.items.toLocaleString()}</Stat>
      {retries > 0 && (
        <Tooltip content="Traces beyond one per item: retries, or traces without an item ID. They count in cost and errors.">
          <span>
            <Stat label="Traces">{e.traces.toLocaleString()}</Stat>
          </span>
        </Tooltip>
      )}
      <Stat label="Errors">{e.errors ? <span className="text-danger">{e.errors}</span> : "0"}</Stat>
      <Stat label="Cost">
        <CostText cost={e.cost} unpriced={e.unpriced} hasTokens={e.tokens_in + e.tokens_out > 0} />
      </Stat>
      <Stat label="p50">{formatDuration(e.p50_ns)}</Stat>
      <Stat label="p95">{formatDuration(e.p95_ns)}</Stat>
      <Tooltip content={`${formatAbsolute(e.first_ns)} → ${formatAbsolute(e.end_ns)}`}>
        <span>
          <Stat label="Started">
            {formatRelative(e.first_ns, now)} <span className="font-normal text-muted">· took {formatDuration(e.end_ns - e.first_ns)}</span>
          </Stat>
        </span>
      </Tooltip>
    </div>
  );
}

function ItemScores({ scores }: { scores: ItemScoreSummary[] }) {
  return (
    <Card title="Item scores" right={<span className="text-[12px] text-muted">On the latest trace of each item</span>}>
      <table className={tableCls}>
        <thead className="text-muted">
          <tr>
            <th className={cn(th, "text-left")}>Name</th>
            <th className={cn(th, "text-right")}>Items</th>
            <th className={cn(th, "text-right")}>Value</th>
            <th className={cn(th, "hidden text-left lg:table-cell")}>Labels</th>
            <th className={cn(th, "hidden text-left md:table-cell")}>Better</th>
          </tr>
        </thead>
        <tbody className="tabular">
          {scores.map((s) => (
            <tr key={s.name} className="border-t">
              <td className={cn(td, nameCell, "font-mono")}>{s.name}</td>
              <td className={cn(td, "text-right")}>{s.count.toLocaleString()}</td>
              <td className={cn(td, "text-right")}>{s.avg === null ? "—" : s.is_bool ? `${Math.round(s.avg * 100)}% true` : `avg ${formatNumber(s.avg)}`}</td>
              <td className={cn(td, "hidden max-w-72 truncate lg:table-cell")}>
                <Labels summary={s} />
              </td>
              <td className={cn(td, "hidden md:table-cell")}>
                <DirectionSelect name={s.name} value={s.direction} disabled={s.values === 0} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </Card>
  );
}

// ---------------------------------------------------------------- sorting

type SortDir = "asc" | "desc";

function useSort(initial: string) {
  const [sort, setSort] = useState<{ key: string; dir: SortDir }>({ key: initial, dir: "asc" });
  const by = (key: string) => setSort((s) => (s.key === key ? { key, dir: s.dir === "asc" ? "desc" : "asc" } : { key, dir: key === initial ? "asc" : "desc" }));
  return { sort, by };
}

/** Sorts rows by a value; missing values go last whatever the direction. */
function sortRows<T>(rows: T[], value: (r: T) => string | number | undefined, dir: SortDir): T[] {
  const coll = new Intl.Collator(undefined, { numeric: true });
  return [...rows].sort((a, b) => {
    const x = value(a);
    const y = value(b);
    if (x === undefined || y === undefined) return x === y ? 0 : x === undefined ? 1 : -1;
    const c = typeof x === "number" && typeof y === "number" ? x - y : coll.compare(String(x), String(y));
    return dir === "asc" ? c : -c;
  });
}

function SortTh({ k, sort, by, className, children }: { k: string; sort: { key: string; dir: SortDir }; by: (k: string) => void; className?: string; children: ReactNode }) {
  const active = sort.key === k;
  const Icon = sort.dir === "asc" ? ArrowUp : ArrowDown;
  return (
    <th className={cn(th, className)} aria-sort={active ? (sort.dir === "asc" ? "ascending" : "descending") : undefined}>
      <button onClick={() => by(k)} className={cn("inline-flex cursor-pointer items-center gap-1 hover:text-foreground", active && "text-foreground")}>
        {children}
        {active && <Icon className="size-3" />}
      </button>
    </th>
  );
}

// ---------------------------------------------------------------- items

const textCell = "max-w-64 truncate text-muted";

/** A score in a cell: its value and label, the explanation on hover. */
function ScoreCell({ s }: { s?: Score }) {
  if (!s) return <span className="text-muted">—</span>;
  const text = (
    <span>
      {s.value !== undefined && formatValue(s.value)}
      {s.value !== undefined && s.label && " "}
      {s.label}
    </span>
  );
  return s.explanation ? <Tooltip content={<span className="whitespace-pre-wrap">{s.explanation}</span>}>{text}</Tooltip> : text;
}

function ItemsCard({ items, total, name }: { items: ExperimentItem[]; total: number; name: string }) {
  const navigate = useNavigate();
  const names = useMemo(() => scoreNames(items.map((i) => i.scores)), [items]);
  const { sort, by } = useSort("item");
  const rows = useMemo(() => {
    const value = (it: ExperimentItem): string | number | undefined => {
      if (sort.key === "item") return it.item;
      if (sort.key === "duration") return it.trace.end_ns - it.trace.start_ns;
      if (sort.key === "cost") return it.trace.cost;
      if (sort.key === "status") return it.trace.status;
      const s = it.scores.find((x) => x.name === sort.key.slice(6));
      return scoreNumber(s) ?? s?.label;
    };
    return sortRows(items, value, sort.dir);
  }, [items, sort]);
  return (
    <Card title={`Items ${total.toLocaleString()}`} right={items.length < total && <span className="text-[12px] text-muted">First {items.length.toLocaleString()}</span>}>
      {items.length === 0 ? (
        <Empty>No trace of this experiment has an item ID (symod.experiment.item.id).</Empty>
      ) : (
        <table className={tableCls}>
          <thead className="text-muted">
            <tr>
              <SortTh k="item" sort={sort} by={by} className="text-left">
                Item
              </SortTh>
              <th className={cn(th, "text-left")}>Input</th>
              <th className={cn(th, "hidden text-left lg:table-cell")}>Output</th>
              {names.map((n) => (
                <SortTh key={n} k={`score:${n}`} sort={sort} by={by} className="text-right font-mono">
                  {n}
                </SortTh>
              ))}
              <SortTh k="duration" sort={sort} by={by} className="text-right">
                Duration
              </SortTh>
              <SortTh k="cost" sort={sort} by={by} className="text-right">
                Cost
              </SortTh>
              <SortTh k="status" sort={sort} by={by} className="text-left">
                Status
              </SortTh>
            </tr>
          </thead>
          <tbody className="tabular">
            {rows.map((it) => (
              <tr key={it.item} className="cursor-pointer border-t hover:bg-surface" onClick={() => navigate(`/traces/${it.trace.trace_id}`)}>
                <td className={cn(td, "max-w-48 truncate font-mono")} title={it.item}>
                  {it.item}
                  {it.runs > 1 && (
                    <Link
                      to={experimentTraces(name, it.item)}
                      onClick={(e) => e.stopPropagation()}
                      className="ml-1.5 rounded bg-surface-2 px-1 text-[11px] text-muted hover:text-foreground"
                      title={`${it.runs} runs; the latest counts. Click for all.`}
                    >
                      ×{it.runs}
                    </Link>
                  )}
                </td>
                <td className={cn(td, textCell)} title={it.input}>
                  {it.input || "—"}
                </td>
                <td className={cn(td, textCell, "hidden lg:table-cell")} title={it.output}>
                  {it.output || "—"}
                </td>
                {names.map((n) => (
                  <td key={n} className={cn(td, "text-right")}>
                    <ScoreCell s={it.scores.find((s) => s.name === n)} />
                  </td>
                ))}
                <td className={cn(td, "text-right")}>{formatDuration(it.trace.end_ns - it.trace.start_ns)}</td>
                <td className={cn(td, "text-right")}>
                  <CostText cost={it.trace.cost} unpriced={it.trace.unpriced} hasTokens={it.trace.tokens_in + it.trace.tokens_out > 0} />
                </td>
                <td className={td}>
                  <StatusCell status={it.trace.status} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Card>
  );
}

function Unassigned({ traces, count, name }: { traces: TraceSummary[]; count: number; name: string }) {
  const navigate = useNavigate();
  const now = useNow();
  return (
    <Card
      title={`Traces without an item ${count}`}
      right={<span className="text-[12px] text-muted">Not in the items above: they have no symod.experiment.item.id</span>}
    >
      <table className={tableCls}>
        <tbody className="tabular">
          {traces.map((t) => (
            <tr key={t.trace_id} className="cursor-pointer border-t first:border-t-0 hover:bg-surface" onClick={() => navigate(`/traces/${t.trace_id}`)}>
              <td className={cn(td, "w-28 text-muted")}>{formatRelative(t.start_ns, now)}</td>
              <td className={cn(td, nameCell)}>{t.name}</td>
              <td className={cn(td, "text-right")}>{formatDuration(t.end_ns - t.start_ns)}</td>
              <td className={td}>
                <StatusCell status={t.status} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {count > traces.length && (
        <div className="border-t px-3 py-2 text-[12px]">
          <TraceLink to={experimentTraces(name)}>All {count} in the trace list</TraceLink>
        </div>
      )}
    </Card>
  );
}

// ---------------------------------------------------------------- compare

/**
 * A change from a to b: an arrow and the difference, green when better and
 * red when worse by the direction, grey without one. The arrow means the
 * color is never the only sign.
 */
function Delta({ a, b, direction, format }: { a?: number; b?: number; direction: ScoreDirection; format: (d: number) => string }) {
  if (a === undefined || b === undefined) return <span className="text-muted">—</span>;
  const diff = b - a;
  if (Math.abs(diff) < 1e-12) return <span className="text-muted">=</span>;
  const good = better(a, b, direction);
  const Icon = diff > 0 ? ArrowUpRight : ArrowDownRight;
  return (
    <span className={cn("inline-flex items-center", good === null ? "text-muted" : good ? "text-good" : "text-danger")}>
      <Icon className="size-3.5" />
      {diff > 0 ? "+" : "−"}
      {format(Math.abs(diff))}
    </span>
  );
}

const sig = new Intl.NumberFormat(undefined, { maximumSignificantDigits: 2 });
const pts = (d: number) => `${Math.round(d * 100)} pts`;

interface MetricRow {
  label: ReactNode;
  a?: number;
  b?: number;
  show: (v: number) => ReactNode;
  diff: (d: number) => string;
  direction: ScoreDirection;
  /** Shown instead of a and b, with no change: label-only scores. */
  text?: [string, string];
}

export function ComparePage() {
  const [params] = useSearchParams();
  const a = params.get("a") ?? "";
  const b = params.get("b") ?? "";
  const service = params.get("service");
  const { data, error } = useQuery({
    queryKey: ["experiment", "compare", a, b],
    queryFn: () => compareExperiments(a, b),
    enabled: !!a && !!b,
    refetchInterval: useLiveInterval(10_000),
    retry: (n, err) => !notFound(err) && n < 2,
  });
  return (
    <>
      <TopBar>
        <Back service={service} />
        <span className="shrink-0 font-semibold">Compare</span>
      </TopBar>
      <div className="min-h-0 flex-1 overflow-auto">
        {!a || !b ? (
          <div className="p-6 text-[13px] text-muted">Tick two experiments in the list to compare them.</div>
        ) : error ? (
          <div className="p-6 text-[13px] text-muted">{notFound(error) ? "One of these experiments has no trace." : `Could not compare: ${error.message}`}</div>
        ) : !data ? (
          <div className="p-6 text-[13px] text-muted">Loading…</div>
        ) : (
          <Comparison c={data} />
        )}
      </div>
    </>
  );
}

function Comparison({ c }: { c: Awaited<ReturnType<typeof compareExperiments>> }) {
  const directions = new Map<string, ScoreDirection>();
  for (const s of [...c.a.item_scores, ...c.b.item_scores]) directions.set(s.name, s.direction);
  for (const ch of c.changes) directions.set(ch.name, ch.direction);
  const dir = (n: string) => directions.get(n) ?? "higher";

  const rows: MetricRow[] = [
    { label: "Items", a: c.a.items, b: c.b.items, show: (v) => v.toLocaleString(), diff: (d) => d.toLocaleString(), direction: "none" },
    { label: "Errors", a: c.a.errors, b: c.b.errors, show: (v) => v.toLocaleString(), diff: (d) => d.toLocaleString(), direction: "lower" },
    { label: "Cost", a: c.a.cost, b: c.b.cost, show: formatCost, diff: formatCost, direction: "lower" },
    { label: "Latency p50", a: c.a.p50_ns, b: c.b.p50_ns, show: formatDuration, diff: formatDuration, direction: "lower" },
    { label: "Latency p95", a: c.a.p95_ns, b: c.b.p95_ns, show: formatDuration, diff: formatDuration, direction: "lower" },
  ];
  for (const n of scoreNames([c.a.scores, c.b.scores])) {
    const sa = c.a.scores.find((s) => s.name === n);
    const sb = c.b.scores.find((s) => s.name === n);
    const bool = typeof (sa ?? sb)?.value === "boolean";
    rows.push({
      label: (
        <span>
          <span className="font-mono">{n}</span> <span className="text-muted">experiment score</span>
        </span>
      ),
      a: scoreNumber(sa),
      b: scoreNumber(sb),
      show: (v) => (bool ? formatValue(v === 1) : formatNumber(v)),
      diff: bool ? () => "changed" : (d) => sig.format(d),
      direction: dir(n),
    });
  }
  const itemNames = [...new Set([...c.a.item_scores, ...c.b.item_scores].map((s) => s.name))].sort();
  for (const n of itemNames) {
    const sa = c.a.item_scores.find((s) => s.name === n);
    const sb = c.b.item_scores.find((s) => s.name === n);
    const bool = (sa ?? sb)!.is_bool;
    if ((sa?.values ?? 0) === 0 && (sb?.values ?? 0) === 0) {
      // Labels only: the most frequent one on each side, no change computed.
      rows.push({
        label: (
          <span>
            <span className="font-mono">{n}</span> <span className="text-muted">most frequent label</span>
          </span>
        ),
        text: [summaryText(sa), summaryText(sb)],
        show: String,
        diff: String,
        direction: "none",
      });
      continue;
    }
    rows.push({
      label: (
        <span>
          <span className="font-mono">{n}</span> <span className="text-muted">{bool ? "share of true" : "average"}</span>
        </span>
      ),
      a: sa?.avg ?? undefined,
      b: sb?.avg ?? undefined,
      show: (v) => (bool ? `${Math.round(v * 100)}%` : formatNumber(v)),
      diff: bool ? pts : (d) => sig.format(d),
      direction: dir(n),
    });
  }

  return (
    <div className="mx-auto flex max-w-[1600px] flex-col gap-4 p-4">
      <div className="grid grid-cols-1 items-start gap-4 xl:grid-cols-5">
        <Card className="xl:col-span-3" title="Summary">
          <table className={tableCls}>
            <thead className="text-muted">
              <tr>
                <th className={cn(th, "text-left")} />
                <th className={cn(th, "max-w-56 truncate text-right")}>
                  <ExperimentName tag="A" e={c.a} />
                </th>
                <th className={cn(th, "max-w-56 truncate text-right")}>
                  <ExperimentName tag="B" e={c.b} />
                </th>
                <th className={cn(th, "text-right")}>Change</th>
              </tr>
            </thead>
            <tbody className="tabular">
              {rows.map((r, i) => (
                <tr key={i} className="border-t">
                  <td className={cn(td, "w-full min-w-44")}>{r.label}</td>
                  <td className={cn(td, "text-right")}>{r.text ? r.text[0] : r.a === undefined ? <span className="text-muted">—</span> : r.show(r.a)}</td>
                  <td className={cn(td, "text-right")}>{r.text ? r.text[1] : r.b === undefined ? <span className="text-muted">—</span> : r.show(r.b)}</td>
                  <td className={cn(td, "text-right")}>
                    <Delta a={r.a} b={r.b} direction={r.direction} format={r.diff} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
        <Card className="xl:col-span-2" title="Item by item" right={<span className="text-[12px] text-muted">{c.items.length.toLocaleString()} items in both</span>}>
          {c.changes.length === 0 ? (
            <Empty>No score with a value on the same item in both.</Empty>
          ) : (
            <table className={tableCls}>
              <thead className="text-muted">
                <tr>
                  <th className={cn(th, "text-left")}>Score</th>
                  <th className={cn(th, "text-right")}>Better</th>
                  <th className={cn(th, "text-right")}>Worse</th>
                  <th className={cn(th, "text-right")}>Same</th>
                </tr>
              </thead>
              <tbody className="tabular">
                {c.changes.map((ch) => (
                  <tr key={ch.name} className="border-t">
                    <td className={cn(td, nameCell, "font-mono")}>{ch.name}</td>
                    {ch.direction === "none" ? (
                      <td colSpan={2} className={cn(td, "text-right text-muted")}>
                        {ch.changed} changed
                      </td>
                    ) : (
                      <>
                        <td className={cn(td, "text-right")}>
                          {ch.better > 0 ? (
                            <span className="inline-flex items-center text-good">
                              <ArrowUpRight className="size-3.5" />
                              {ch.better}
                            </span>
                          ) : (
                            <span className="text-muted">0</span>
                          )}
                        </td>
                        <td className={cn(td, "text-right")}>
                          {ch.worse > 0 ? (
                            <span className="inline-flex items-center text-danger">
                              <ArrowDownRight className="size-3.5" />
                              {ch.worse}
                            </span>
                          ) : (
                            <span className="text-muted">0</span>
                          )}
                        </td>
                      </>
                    )}
                    <td className={cn(td, "text-right text-muted")}>{ch.same}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </Card>
      </div>
      <PairsCard c={c} dir={dir} />
      {(c.only_a.length > 0 || c.only_b.length > 0) && (
        <div className="grid grid-cols-1 items-start gap-4 lg:grid-cols-2">
          <OnlyCard tag="A" e={c.a} items={c.only_a} />
          <OnlyCard tag="B" e={c.b} items={c.only_b} />
        </div>
      )}
    </div>
  );
}

function ExperimentName({ tag, e }: { tag: string; e: ExperimentSummary }) {
  return (
    <Link to={experimentPath(e.name)} className="hover:text-foreground hover:underline" title={e.name}>
      <span className="mr-1 rounded bg-surface-2 px-1 text-[11px] font-semibold">{tag}</span>
      <span className="inline-block max-w-48 truncate align-bottom font-mono">{e.name}</span>
    </Link>
  );
}

/** One score of an item, a → b, colored by the score's direction. */
function PairScore({ a, b, direction }: { a?: Score; b?: Score; direction: ScoreDirection }) {
  if (!a && !b) return <span className="text-muted">—</span>;
  const x = scoreNumber(a);
  const y = scoreNumber(b);
  const good = better(x, y, direction);
  const show = (s?: Score) => (s ? [s.value !== undefined ? formatValue(s.value) : "", s.label ?? ""].filter(Boolean).join(" ") : "—");
  const same = show(a) === show(b);
  return (
    <span className={cn("inline-flex items-center gap-1", good === true && "text-good", good === false && "text-danger")}>
      {same ? (
        <span className="text-muted">{show(b)}</span>
      ) : (
        <>
          <span className={good === null ? "text-muted" : undefined}>{show(a)}</span>
          {good === true ? <ArrowUpRight className="size-3" /> : good === false ? <ArrowDownRight className="size-3" /> : <span className="text-muted">→</span>}
          <span className="font-medium">{show(b)}</span>
        </>
      )}
    </span>
  );
}

function PairsCard({ c, dir }: { c: Awaited<ReturnType<typeof compareExperiments>>; dir: (n: string) => ScoreDirection }) {
  const navigate = useNavigate();
  const names = useMemo(() => scoreNames(c.items.flatMap((p) => [p.a.scores, p.b.scores])), [c.items]);
  const { sort, by } = useSort("item");
  const rows = useMemo(() => {
    const value = (p: (typeof c.items)[number]): string | number | undefined => {
      if (sort.key === "item") return p.item;
      if (sort.key === "duration") return p.b.trace.end_ns - p.b.trace.start_ns - (p.a.trace.end_ns - p.a.trace.start_ns);
      if (sort.key === "cost") return p.b.trace.cost - p.a.trace.cost;
      const n = sort.key.slice(6);
      const x = scoreNumber(p.a.scores.find((s) => s.name === n));
      const y = scoreNumber(p.b.scores.find((s) => s.name === n));
      if (x === undefined || y === undefined) return undefined;
      // Sorted by how much better: regressions first when ascending.
      return dir(n) === "lower" ? x - y : y - x;
    };
    return sortRows(c.items, value, sort.dir);
  }, [c.items, sort, dir]);
  return (
    <Card title="Items in both" right={<span className="text-[12px] text-muted">A → B; sort a score to see the regressions first</span>}>
      {c.items.length === 0 ? (
        <Empty>No item ID is in both experiments.</Empty>
      ) : (
        <table className={tableCls}>
          <thead className="text-muted">
            <tr>
              <SortTh k="item" sort={sort} by={by} className="text-left">
                Item
              </SortTh>
              <th className={cn(th, "text-left")}>Input</th>
              {names.map((n) => (
                <SortTh key={n} k={`score:${n}`} sort={sort} by={by} className="text-right font-mono">
                  {n}
                </SortTh>
              ))}
              <SortTh k="duration" sort={sort} by={by} className="text-right">
                Duration
              </SortTh>
              <SortTh k="cost" sort={sort} by={by} className="text-right">
                Cost
              </SortTh>
              <th className={cn(th, "text-left")}>Traces</th>
            </tr>
          </thead>
          <tbody className="tabular">
            {rows.map((p) => {
              const da = p.a.trace.end_ns - p.a.trace.start_ns;
              const db = p.b.trace.end_ns - p.b.trace.start_ns;
              return (
                <tr key={p.item} className="cursor-pointer border-t hover:bg-surface" onClick={() => navigate(`/traces/${p.b.trace.trace_id}`)}>
                  <td className={cn(td, "max-w-48 truncate font-mono")} title={p.item}>
                    {p.item}
                  </td>
                  <td className={cn(td, textCell)} title={p.b.input || p.a.input}>
                    {p.b.input || p.a.input || "—"}
                  </td>
                  {names.map((n) => (
                    <td key={n} className={cn(td, "text-right")}>
                      <PairScore a={p.a.scores.find((s) => s.name === n)} b={p.b.scores.find((s) => s.name === n)} direction={dir(n)} />
                    </td>
                  ))}
                  <td className={cn(td, "text-right")}>
                    <Tooltip content={`${formatDuration(da)} → ${formatDuration(db)}`}>
                      <span>
                        {formatDuration(db)} <Delta a={da} b={db} direction="lower" format={formatDuration} />
                      </span>
                    </Tooltip>
                  </td>
                  <td className={cn(td, "text-right")}>
                    <Tooltip content={`${formatCost(p.a.trace.cost)} → ${formatCost(p.b.trace.cost)}`}>
                      <span>
                        {formatCost(p.b.trace.cost)} <Delta a={p.a.trace.cost} b={p.b.trace.cost} direction="lower" format={formatCost} />
                      </span>
                    </Tooltip>
                  </td>
                  <td className={td} onClick={(e) => e.stopPropagation()}>
                    <span className="inline-flex items-center gap-2">
                      <TraceTag tag="A" t={p.a.trace} />
                      <TraceTag tag="B" t={p.b.trace} />
                    </span>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
    </Card>
  );
}

/** A link to one side's trace, red when it failed. */
function TraceTag({ tag, t }: { tag: string; t: TraceSummary }) {
  return (
    <Link
      to={`/traces/${t.trace_id}`}
      className={cn(
        "inline-flex items-center gap-1 rounded border px-1.5 text-[11px] hover:bg-surface-2",
        t.status === "error" ? "border-danger/40 text-danger" : "text-muted hover:text-foreground",
      )}
      title={t.status === "error" ? `${tag} failed` : `Open ${tag}'s trace`}
    >
      {t.status === "error" && <AlertCircle className="size-3" />}
      {tag}
    </Link>
  );
}

function OnlyCard({ tag, e, items }: { tag: string; e: ExperimentSummary; items: ExperimentItem[] }) {
  const navigate = useNavigate();
  return (
    <Card
      title={
        <span>
          Only in <ExperimentName tag={tag} e={e} />
        </span>
      }
      right={<span className="text-[12px] text-muted">{items.length.toLocaleString()}</span>}
    >
      {items.length === 0 ? (
        <Empty>None.</Empty>
      ) : (
        <table className={tableCls}>
          <tbody className="tabular">
            {items.map((it) => (
              <tr key={it.item} className="cursor-pointer border-t first:border-t-0 hover:bg-surface" onClick={() => navigate(`/traces/${it.trace.trace_id}`)}>
                <td className={cn(td, "max-w-48 truncate font-mono")}>{it.item}</td>
                <td className={cn(td, nameCell, "text-muted")} title={it.input}>
                  {it.input || "—"}
                </td>
                <td className={td}>
                  <StatusCell status={it.trace.status} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Card>
  );
}
