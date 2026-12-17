import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { AlertCircle, ArrowDown, ArrowDownRight, ArrowUpRight, Info } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { BarChart, Legend, type ChartPoint, type ChartSeries } from "@/components/BarChart";
import { TopBar } from "@/components/Layout";
import { Tooltip } from "@/components/ui/tooltip";
import { getStats, type Stats, type StatsRange, type ToolStats } from "@/lib/api";
import { useLiveInterval } from "@/lib/prefs";
import { cn, formatCost, formatDuration, formatRelative, formatTokens } from "@/lib/utils";

const RANGES: { value: StatsRange; label: string; previous: string }[] = [
  { value: "24h", label: "24 hours", previous: "previous 24h" },
  { value: "7d", label: "7 days", previous: "previous 7 days" },
  { value: "30d", label: "30 days", previous: "previous 30 days" },
  // On narrow screens the value itself is the label: 24h, 7d, 30d.
];

const COST: ChartSeries[] = [{ label: "Cost", color: "var(--accent)" }];
const TOKENS: ChartSeries[] = [
  { label: "Input", color: "var(--series-in)" },
  { label: "Output", color: "var(--series-out)" },
];
const TRACES: ChartSeries[] = [
  { label: "OK", color: "var(--series-neutral)" },
  { label: "Errors", color: "var(--danger)" },
];

export function DashboardPage() {
  const [params, setParams] = useSearchParams();
  const service = params.get("service") ?? undefined;
  const range = (RANGES.find((r) => r.value === params.get("range"))?.value ?? "24h") as StatsRange;
  const { data, error } = useQuery({
    queryKey: ["stats", range, service],
    queryFn: () => getStats(range, service),
    refetchInterval: useLiveInterval(10_000),
    placeholderData: keepPreviousData,
  });

  const setRange = (r: StatsRange) => {
    const next = new URLSearchParams(params);
    if (r === "24h") next.delete("range");
    else next.set("range", r);
    setParams(next, { replace: true });
  };

  return (
    <>
      <TopBar>
        <span className="font-medium">Dashboard</span>
        <RangePicker value={range} onChange={setRange} />
      </TopBar>
      <div className="min-h-0 flex-1 overflow-auto">
        {error ? (
          <div className="p-6 text-[13px] text-danger">Could not load stats: {String(error)}</div>
        ) : !data ? (
          <div className="p-6 text-[13px] text-muted">Loading…</div>
        ) : (
          <Dashboard stats={data} range={range} service={service} />
        )}
      </div>
    </>
  );
}

function RangePicker({ value, onChange }: { value: StatsRange; onChange: (r: StatsRange) => void }) {
  return (
    <div className="ml-2 flex shrink-0 rounded-md border bg-background p-0.5" role="radiogroup" aria-label="Time range">
      {RANGES.map((r) => (
        <button
          key={r.value}
          role="radio"
          aria-checked={value === r.value}
          onClick={() => onChange(r.value)}
          className={cn(
            "h-6 cursor-pointer rounded px-2 text-[12px] whitespace-nowrap",
            value === r.value ? "bg-surface-2 font-medium text-foreground" : "text-muted hover:text-foreground",
          )}
        >
          <span className="hidden md:inline">{r.label}</span>
          <span className="md:hidden">{r.value}</span>
        </button>
      ))}
    </div>
  );
}

function Dashboard({ stats, range, service }: { stats: Stats; range: StatsRange; service?: string }) {
  const t = stats.totals;
  const p = stats.previous;
  const prevLabel = RANGES.find((r) => r.value === range)!.previous;
  const points = (f: (b: Stats["series"][number]) => number[]): ChartPoint[] => stats.series.map((b) => ({ t: b.t, values: f(b) }));

  if (t.traces === 0 && p.traces === 0 && stats.services.length === 0) {
    return <NoData />;
  }

  return (
    <div className="mx-auto flex max-w-[1400px] flex-col gap-4 p-4">
      <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-5">
        <Kpi
          label="Cost"
          value={formatCost(t.cost)}
          delta={<Delta cur={t.cost} prev={p.cost} label={prevLabel} />}
          sub={t.unpriced > 0 ? <UnpricedNote n={t.unpriced} /> : `${formatCost(t.traces ? t.cost / t.traces : 0)} per trace`}
        />
        <Kpi
          label="Tokens"
          value={formatTokens(t.tokens_in + t.tokens_out)}
          delta={<Delta cur={t.tokens_in + t.tokens_out} prev={p.tokens_in + p.tokens_out} label={prevLabel} />}
          sub={
            <>
              {formatTokens(t.tokens_in)} in · {formatTokens(t.tokens_out)} out
              {t.cache_read > 0 && t.tokens_in > 0 && <> · {Math.round((t.cache_read / t.tokens_in) * 100)}% cached</>}
            </>
          }
        />
        <Kpi
          label="Traces"
          value={t.traces.toLocaleString()}
          delta={<Delta cur={t.traces} prev={p.traces} label={prevLabel} />}
          sub={`${t.llm_calls.toLocaleString()} LLM calls`}
        />
        <Kpi
          label="Error rate"
          value={t.traces ? `${((t.errors / t.traces) * 100).toFixed(t.errors && t.errors / t.traces < 0.1 ? 1 : 0)}%` : "—"}
          icon={t.errors > 0 ? <AlertCircle className="size-4 text-danger" /> : undefined}
          sub={`${t.errors.toLocaleString()} failed trace${t.errors === 1 ? "" : "s"}`}
        />
        <Kpi label="Latency p50" value={t.traces ? formatDuration(t.p50_ns) : "—"} sub={t.traces ? `p95 ${formatDuration(t.p95_ns)}` : "per trace"} />
      </div>

      <div className="grid grid-cols-1 gap-3 xl:grid-cols-3">
        <ChartCard
          title="Cost"
          total={formatCost(t.cost)}
          series={COST}
          data={points((b) => [b.cost])}
          range={range}
          bucketNs={stats.bucket_ns}
          format={formatCost}
        />
        <ChartCard
          title="Tokens"
          total={formatTokens(t.tokens_in + t.tokens_out)}
          series={TOKENS}
          data={points((b) => [b.tokens_in, b.tokens_out])}
          range={range}
          bucketNs={stats.bucket_ns}
          format={formatTokens}
        />
        <ChartCard
          title="Traces"
          total={t.traces.toLocaleString()}
          series={TRACES}
          data={points((b) => [b.traces - b.errors, b.errors])}
          range={range}
          bucketNs={stats.bucket_ns}
          format={(v) => v.toLocaleString()}
        />
      </div>

      <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
        <ModelsTable stats={stats} />
        <ProjectsTable stats={stats} />
      </div>
      <div className="grid grid-cols-1 items-start gap-3 2xl:grid-cols-2">
        <ToolsTable stats={stats} service={service} />
        <TopTraces stats={stats} />
      </div>
    </div>
  );
}

function Card({ title, right, children, className }: { title: ReactNode; right?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <section className={cn("rounded-lg border bg-background", className)}>
      <header className="flex h-10 items-center gap-2 border-b px-3">
        <h2 className="text-[13px] font-medium">{title}</h2>
        <div className="ml-auto flex items-center gap-3">{right}</div>
      </header>
      <div className="overflow-x-auto">{children}</div>
    </section>
  );
}

function Kpi({ label, value, sub, delta, icon }: { label: string; value: string; sub?: ReactNode; delta?: ReactNode; icon?: ReactNode }) {
  return (
    <div className="rounded-lg border bg-background px-3.5 py-3">
      <div className="flex items-center gap-1.5 text-[12px] text-muted">
        {label}
        {icon}
      </div>
      <div className="mt-1 flex items-baseline gap-2">
        <span className="text-[22px] font-semibold tracking-tight">{value}</span>
        {delta}
      </div>
      {sub && <div className="mt-0.5 truncate text-[12px] text-muted">{sub}</div>}
    </div>
  );
}

/** Change against the previous window. Neutral ink: more cost or traces is not good or bad by itself. */
function Delta({ cur, prev, label }: { cur: number; prev: number; label: string }) {
  if (prev === 0) return null;
  const pct = ((cur - prev) / prev) * 100;
  const up = pct >= 0;
  const Icon = up ? ArrowUpRight : ArrowDownRight;
  return (
    <Tooltip content={`vs ${label}`}>
      <span className="inline-flex items-center text-[12px] text-muted tabular">
        <Icon className="size-3.5" />
        {Math.abs(pct) >= 1000 ? ">999" : Math.abs(pct).toFixed(0)}%
      </span>
    </Tooltip>
  );
}

function UnpricedNote({ n }: { n: number }) {
  return (
    <Tooltip content="These spans use a model with no price, so the cost leaves them out. Add the model to a JSON file and point SYMOD_PRICES to it.">
      <span className="inline-flex items-center gap-1">
        <Info className="size-3" />
        {n.toLocaleString()} span{n === 1 ? "" : "s"} without a price
      </span>
    </Tooltip>
  );
}

function ChartCard(props: {
  title: string;
  total: string;
  series: ChartSeries[];
  data: ChartPoint[];
  range: StatsRange;
  bucketNs: number;
  format: (v: number) => string;
}) {
  const [view, setView] = useState<"chart" | "table">("chart");
  return (
    <Card
      title={
        <span className="inline-flex items-baseline gap-2">
          {props.title}
          <span className="font-normal text-muted tabular">{props.total}</span>
        </span>
      }
      right={
        <>
          {props.series.length > 1 && <Legend series={props.series} />}
          <ViewToggle value={view} onChange={setView} />
        </>
      }
    >
      <div className="p-2">
        {view === "chart" ? (
          <BarChart data={props.data} series={props.series} range={props.range} bucketNs={props.bucketNs} format={props.format} />
        ) : (
          <SeriesTable {...props} />
        )}
      </div>
    </Card>
  );
}

function ViewToggle({ value, onChange }: { value: "chart" | "table"; onChange: (v: "chart" | "table") => void }) {
  return (
    <div className="flex rounded border text-[11px]" role="radiogroup" aria-label="View">
      {(["chart", "table"] as const).map((v) => (
        <button
          key={v}
          role="radio"
          aria-checked={value === v}
          onClick={() => onChange(v)}
          className={cn("cursor-pointer px-1.5 py-0.5 capitalize", value === v ? "bg-surface-2 text-foreground" : "text-muted hover:text-foreground")}
        >
          {v}
        </button>
      ))}
    </div>
  );
}

const rowTime = (ns: number, bucketNs: number) =>
  new Intl.DateTimeFormat(undefined, bucketNs >= 86400e9 ? { weekday: "short", month: "short", day: "numeric" } : { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }).format(
    new Date(ns / 1e6),
  );

function SeriesTable({ data, series, bucketNs, format }: { data: ChartPoint[]; series: ChartSeries[]; bucketNs: number; format: (v: number) => string }) {
  return (
    <div className="h-[168px] overflow-auto">
      <table className={tableCls}>
        <thead className="sticky top-0 bg-background text-muted">
          <tr>
            <th className="px-2 py-1 text-left font-normal">Time</th>
            {series.map((s) => (
              <th key={s.label} className="px-2 py-1 text-right font-normal">
                {s.label}
              </th>
            ))}
          </tr>
        </thead>
        <tbody className="tabular">
          {[...data].reverse().map((d) => (
            <tr key={d.t} className="border-t">
              <td className="px-2 py-1 text-muted">{rowTime(d.t, bucketNs)}</td>
              {d.values.map((v, k) => (
                <td key={k} className="px-2 py-1 text-right">
                  {format(v)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function CostCell({ cost, unpriced }: { cost: number; unpriced: number }) {
  if (!cost && unpriced)
    return (
      <Tooltip content="No price for this model. Add it with SYMOD_PRICES.">
        <span className="text-muted">no price</span>
      </Tooltip>
    );
  return (
    <span>
      {formatCost(cost)}
      {unpriced > 0 && (
        <Tooltip content={`${unpriced} span(s) without a price are not included`}>
          <span className="text-muted">+</span>
        </Tooltip>
      )}
    </span>
  );
}

/** The share bar is left out when the tables are side by side on a mid-size screen, so names keep room. */
const shareCol = "lg:hidden xl:table-cell";

/** Thin bar showing a row's share of the column total. */
function Share({ value, total }: { value: number; total: number }) {
  const pct = total > 0 ? (value / total) * 100 : 0;
  return (
    <div className="h-1 w-16 overflow-hidden rounded-full bg-surface-2" title={`${pct.toFixed(0)}% of cost`}>
      <div className="h-full rounded-full bg-accent" style={{ width: `${pct}%` }} />
    </div>
  );
}

const th = "px-3 py-1.5 font-normal";
/** Rows stay on one line; the card scrolls sideways when it is too narrow. */
const tableCls = "w-full text-[12px] whitespace-nowrap";
/** The name column takes the space left and cuts long names. */
const nameCell = "w-full max-w-0 truncate";
const td = "px-3 py-1.5";

function ModelsTable({ stats }: { stats: Stats }) {
  const total = stats.totals.cost;
  return (
    <Card title="By model">
      {stats.models.length === 0 ? (
        <Empty>No model calls in this window</Empty>
      ) : (
        <table className={tableCls}>
          <thead className="text-muted">
            <tr>
              <th className={cn(th, "text-left")}>Model</th>
              <th className={cn(th, "text-right")}>Calls</th>
              <th className={cn(th, "text-right")}>Input</th>
              <th className={cn(th, "text-right")}>Output</th>
              <th className={cn(th, "text-right")}>Cost</th>
              <th className={cn(th, shareCol)} />
            </tr>
          </thead>
          <tbody className="tabular">
            {stats.models.map((m) => (
              <tr key={m.model} className="border-t">
                <td className={cn(td, nameCell, "font-mono")} title={m.model}>{m.model || <span className="text-muted">(no model name)</span>}</td>
                <td className={cn(td, "text-right")}>{m.calls.toLocaleString()}</td>
                <td className={cn(td, "text-right")}>{formatTokens(m.tokens_in)}</td>
                <td className={cn(td, "text-right")}>{formatTokens(m.tokens_out)}</td>
                <td className={cn(td, "text-right")}>
                  <CostCell cost={m.cost} unpriced={m.unpriced} />
                </td>
                <td className={cn(td, "w-20", shareCol)}>
                  <Share value={m.cost} total={total} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Card>
  );
}

function ProjectsTable({ stats }: { stats: Stats }) {
  const navigate = useNavigate();
  const total = stats.totals.cost;
  return (
    <Card title="By project">
      {stats.services.length === 0 ? (
        <Empty>No traces in this window</Empty>
      ) : (
        <table className={tableCls}>
          <thead className="text-muted">
            <tr>
              <th className={cn(th, "text-left")}>Project</th>
              <th className={cn(th, "text-right")}>Traces</th>
              <th className={cn(th, "text-right")}>Errors</th>
              <th className={cn(th, "text-right")}>Tokens</th>
              <th className={cn(th, "text-right")}>Cost</th>
              <th className={cn(th, shareCol)} />
            </tr>
          </thead>
          <tbody className="tabular">
            {stats.services.map((s) => (
              <tr
                key={s.service}
                className="cursor-pointer border-t hover:bg-surface"
                onClick={() => navigate(`/traces?service=${encodeURIComponent(s.service)}`)}
              >
                <td className={cn(td, nameCell)} title={s.service}>{s.service}</td>
                <td className={cn(td, "text-right")}>{s.traces.toLocaleString()}</td>
                <td className={cn(td, "text-right", s.errors > 0 ? "text-danger" : "text-muted")}>{s.errors.toLocaleString()}</td>
                <td className={cn(td, "text-right")}>{formatTokens(s.tokens_in + s.tokens_out)}</td>
                <td className={cn(td, "text-right")}>{formatCost(s.cost)}</td>
                <td className={cn(td, "w-20", shareCol)}>
                  <Share value={s.cost} total={total} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Card>
  );
}

type ToolSort = "calls" | "failed" | "avg" | "p95";

const TOOL_SORT: Record<ToolSort, (t: ToolStats) => number> = {
  calls: (t) => t.calls,
  failed: (t) => t.errors / t.calls,
  avg: (t) => t.avg_ns,
  p95: (t) => t.p95_ns,
};

function ToolsTable({ stats, service }: { stats: Stats; service?: string }) {
  const navigate = useNavigate();
  const [sort, setSort] = useState<ToolSort>("calls");
  const tools = [...stats.tools].sort((a, b) => TOOL_SORT[sort](b) - TOOL_SORT[sort](a) || b.calls - a.calls);
  const open = (t: ToolStats) => {
    const q = new URLSearchParams({ tool: t.name });
    if (t.errors > 0) q.set("tool_failed", "1");
    if (service) q.set("service", service);
    navigate(`/traces?${q}`);
  };
  const head = (key: ToolSort, label: string, title: string) => (
    <th className={cn(th, "text-right")} aria-sort={sort === key ? "descending" : undefined}>
      <button
        onClick={() => setSort(key)}
        title={title}
        className={cn("inline-flex cursor-pointer items-center gap-0.5 hover:text-foreground", sort === key && "text-foreground")}
      >
        {sort === key && <ArrowDown className="size-3" />}
        {label}
      </button>
    </th>
  );
  return (
    <Card
      title="By tool"
      right={stats.tools.length >= 50 && <span className="text-[12px] text-muted">The 50 most called</span>}
    >
      {tools.length === 0 ? (
        <Empty>No tool calls in this window</Empty>
      ) : (
        <div className="max-h-[360px] overflow-auto">
          <table className={tableCls}>
            <thead className="sticky top-0 bg-background text-muted">
              <tr>
                <th className={cn(th, "text-left")}>Tool</th>
                {head("calls", "Calls", "Sort by number of calls")}
                {head("failed", "Failed", "Sort by failure rate")}
                {head("avg", "Avg", "Sort by average duration")}
                {head("p95", "p95", "Sort by p95 duration: 95% of the calls are faster")}
              </tr>
            </thead>
            <tbody className="tabular">
              {tools.map((t) => (
                <tr
                  key={t.name}
                  className="cursor-pointer border-t hover:bg-surface"
                  onClick={() => open(t)}
                  title={t.errors > 0 ? `Open the ${t.failed_traces} trace(s) where ${t.name} failed` : `Open the traces that called ${t.name}`}
                >
                  <td className={cn(td, nameCell, "font-mono")} title={t.name}>{t.name}</td>
                  <td className={cn(td, "text-right")}>{t.calls.toLocaleString()}</td>
                  <td className={cn(td, "text-right", t.errors > 0 ? "text-danger" : "text-muted")}>
                    {t.errors > 0 ? (
                      <>
                        {formatRate(t.errors / t.calls)} <span className="text-muted">({t.errors.toLocaleString()})</span>
                      </>
                    ) : (
                      "0"
                    )}
                  </td>
                  <td className={cn(td, "text-right")}>{formatDuration(t.avg_ns)}</td>
                  <td className={cn(td, "text-right")}>{formatDuration(t.p95_ns)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  );
}

const formatRate = (r: number) => `${(r * 100).toFixed(r < 0.1 ? 1 : 0)}%`;

/** Shown when the card is full width: from 768 px for the project, 1024 px for the model; not at 2xl, where it is half width. */
const wideOnly = { project: "hidden md:table-cell 2xl:hidden", model: "hidden lg:table-cell 2xl:hidden" };

function TopTraces({ stats }: { stats: Stats }) {
  const navigate = useNavigate();
  const now = Date.now();
  return (
    <Card title="Most expensive traces">
      {stats.top_traces.length === 0 ? (
        <Empty>No priced traces in this window</Empty>
      ) : (
        <table className={tableCls}>
          <thead className="text-muted">
            <tr>
              <th className={cn(th, "text-left")}>Name</th>
              <th className={cn(th, "text-left", wideOnly.project)}>Project</th>
              <th className={cn(th, "text-left", wideOnly.model)}>Model</th>
              <th className={cn(th, "text-right")}>Tokens</th>
              <th className={cn(th, "text-right")}>Duration</th>
              <th className={cn(th, "text-right")}>When</th>
              <th className={cn(th, "text-right")}>Cost</th>
            </tr>
          </thead>
          <tbody className="tabular">
            {stats.top_traces.map((t) => (
              <tr key={t.trace_id} className="cursor-pointer border-t hover:bg-surface" onClick={() => navigate(`/traces/${t.trace_id}`)}>
                <td className={cn(td, nameCell, "font-medium")} title={t.name}>
                  <span className="inline-flex max-w-full items-center gap-1.5">
                    {t.status === "error" && <AlertCircle className="size-3.5 text-danger" aria-label="Error" />}
                    <span className="truncate">{t.name}</span>
                  </span>
                </td>
                <td className={cn(td, "text-muted", wideOnly.project)}>{t.service}</td>
                <td className={cn(td, "font-mono text-muted", wideOnly.model)}>{t.model || "—"}</td>
                <td className={cn(td, "text-right")}>{formatTokens(t.tokens_in + t.tokens_out)}</td>
                <td className={cn(td, "text-right")}>{formatDuration(t.end_ns - t.start_ns)}</td>
                <td className={cn(td, "text-right text-muted")}>{formatRelative(t.start_ns, now)}</td>
                <td className={cn(td, "text-right font-medium")}>
                  <CostCell cost={t.cost} unpriced={t.unpriced} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Card>
  );
}

function Empty({ children }: { children: ReactNode }) {
  return <div className="px-3 py-6 text-center text-[12px] text-muted">{children}</div>;
}

function NoData() {
  return (
    <div className="mx-auto max-w-md p-10 text-center">
      <h2 className="text-[15px] font-medium">No traces yet</h2>
      <p className="mt-2 text-[13px] text-muted">
        Cost, tokens and errors show up here once your app sends traces.{" "}
        <Link to="/traces" className="text-accent hover:underline">
          See how to connect it
        </Link>
        .
      </p>
    </div>
  );
}

