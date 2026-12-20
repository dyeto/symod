import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowDownRight, ArrowLeft, ArrowRight, ArrowUpRight, ChevronRight, Gauge } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router";
import { BarChart, Legend, type ChartPoint, type ChartSeries } from "@/components/BarChart";
import { Card, nameCell, RANGES, RangePicker, rowTime, tableCls, td, th, ViewToggle } from "@/components/dash";
import { AuthNote, Code, DocsLink } from "@/components/EmptyState";
import { SDK_INSTALL, sdkRegister } from "@/lib/sdk";
import { TopBar } from "@/components/Layout";
import { Select } from "@/components/ui/select";
import { Tooltip } from "@/components/ui/tooltip";
import { ApiError, getScore, listScores, setScoreDirection, type ScoreDetail, type ScoreDirection, type ScoreSummary, type StatsRange } from "@/lib/api";
import { useAuth, useRole } from "@/lib/auth";
import { useLiveInterval } from "@/lib/prefs";
import { conditionParams, formatAvg, formatNumber } from "@/lib/scores";
import { cn } from "@/lib/utils";

/** The page's range and project, from the URL as on the dashboard. */
function useWindow() {
  const [params, setParams] = useSearchParams();
  const service = params.get("service") ?? undefined;
  const range = (RANGES.find((r) => r.value === params.get("range"))?.value ?? "24h") as StatsRange;
  const setRange = (r: StatsRange) => {
    const next = new URLSearchParams(params);
    if (r === "24h") next.delete("range");
    else next.set("range", r);
    setParams(next, { replace: true });
  };
  return { params, service, range, setRange };
}

export function ScoresPage() {
  const { params, service, range, setRange } = useWindow();
  const navigate = useNavigate();
  const { data, error } = useQuery({
    queryKey: ["scores", range, service],
    queryFn: () => listScores(range, service),
    refetchInterval: useLiveInterval(10_000),
    placeholderData: keepPreviousData,
  });
  const prevLabel = RANGES.find((r) => r.value === range)!.previous;

  return (
    <>
      <TopBar>
        <span className="font-medium">Scores</span>
        <RangePicker value={range} onChange={setRange} />
      </TopBar>
      <div className="min-h-0 flex-1 overflow-auto">
        {error ? (
          <div className="p-6 text-[13px] text-danger">Could not load scores: {String(error)}</div>
        ) : !data ? (
          <div className="p-6 text-[13px] text-muted">Loading…</div>
        ) : data.scores.length === 0 && data.has_scores ? (
          <NoneInWindow range={range} onRange={setRange} service={service} />
        ) : data.scores.length === 0 ? (
          <NoScores />
        ) : (
          <div className="mx-auto flex max-w-[1400px] flex-col gap-4 p-4">
            <Card title="Scores" right={<span className="text-[12px] text-muted">On traces and spans started in this window</span>}>
              <table className={tableCls}>
                <thead className="text-muted">
                  <tr>
                    <th className={cn(th, "text-left")}>Name</th>
                    <th className={cn(th, "text-right")}>Scores</th>
                    <th className={cn(th, "text-right")}>Value</th>
                    <th className={cn(th, "text-right")}>Change</th>
                    <th className={cn(th, "text-left", labelsCol)}>Labels</th>
                    <th className={cn(th, "text-left", betterCol)}>Better</th>
                  </tr>
                </thead>
                <tbody className="tabular">
                  {data.scores.map((s) => (
                    <tr
                      key={s.name}
                      className="cursor-pointer border-t hover:bg-surface"
                      onClick={() => navigate(`/scores/${encodeURIComponent(s.name)}${params.toString() ? `?${params}` : ""}`)}
                    >
                      <td className={cn(td, nameCell, "font-mono")} title={s.name}>
                        {s.name}
                      </td>
                      <td className={cn(td, "text-right")}>{s.count.toLocaleString()}</td>
                      <td className={cn(td, "text-right")}>{formatAvg(s, s.avg)}</td>
                      <td className={cn(td, "text-right")}>
                        <Change summary={s} label={prevLabel} />
                      </td>
                      <td className={cn(td, "max-w-72 truncate", labelsCol)}>
                        <Labels summary={s} />
                      </td>
                      <td className={cn(td, betterCol)} onClick={(e) => e.stopPropagation()}>
                        <DirectionSelect name={s.name} value={s.direction} disabled={s.values === 0} />
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </Card>
          </div>
        )}
      </div>
    </>
  );
}

const changeFmt = new Intl.NumberFormat(undefined, { maximumSignificantDigits: 2 });

/** Narrow screens keep the name, count, value and change; labels and direction are on the score's page. */
const labelsCol = "hidden lg:table-cell";
const betterCol = "hidden md:table-cell";

/**
 * Change of the average against the previous window: in points for
 * booleans. Colored when the score has a direction, with an arrow so the
 * color is never the only sign.
 */
function Change({ summary: s, label }: { summary: Pick<ScoreSummary, "avg" | "previous" | "is_bool" | "direction">; label: string }) {
  if (s.avg === null || s.previous.avg === null) return <span className="text-muted">—</span>;
  const diff = s.is_bool ? (s.avg - s.previous.avg) * 100 : s.avg - s.previous.avg;
  if (Math.abs(diff) < 1e-9) return <span className="text-muted">0</span>;
  const up = diff > 0;
  const better = s.direction === "none" ? null : up === (s.direction === "higher");
  const Icon = up ? ArrowUpRight : ArrowDownRight;
  const text = s.is_bool ? `${up ? "+" : "−"}${Math.round(Math.abs(diff))} pts` : `${up ? "+" : "−"}${changeFmt.format(Math.abs(diff))}`;
  return (
    <Tooltip content={`vs ${label}: ${formatAvg(s, s.previous.avg)}${better === null ? "" : better ? " (better)" : " (worse)"}`}>
      <span className={cn("inline-flex items-center", better === null ? "text-muted" : better ? "text-good" : "text-danger")}>
        <Icon className="size-3.5" />
        {text}
      </span>
    </Tooltip>
  );
}

/** The most frequent labels with their share; all of them on hover. */
export function Labels({ summary: s }: { summary: Pick<ScoreSummary, "labels" | "other_labels"> }) {
  if (s.labels.length === 0) return <span className="text-muted">—</span>;
  const total = s.labels.reduce((a, l) => a + l.count, 0) + s.other_labels;
  const pct = (n: number) => `${Math.round((n / total) * 100)}%`;
  return (
    <Tooltip
      content={
        <div className="flex flex-col gap-0.5 tabular">
          {s.labels.map((l) => (
            <span key={l.label} className="flex justify-between gap-4">
              <span>{l.label}</span>
              <span className="text-muted">
                {l.count.toLocaleString()} · {pct(l.count)}
              </span>
            </span>
          ))}
          {s.other_labels > 0 && (
            <span className="flex justify-between gap-4 text-muted">
              <span>other</span>
              <span>{s.other_labels.toLocaleString()}</span>
            </span>
          )}
        </div>
      }
    >
      <span>
        {s.labels.slice(0, 3).map((l, i) => (
          <span key={l.label}>
            {i > 0 && <span className="text-muted"> · </span>}
            {l.label} <span className="text-muted">{pct(l.count)}</span>
          </span>
        ))}
        {s.labels.length > 3 && <span className="text-muted"> · …</span>}
      </span>
    </Tooltip>
  );
}

const DIRECTIONS: { value: ScoreDirection; label: string; hint: string }[] = [
  { value: "higher", label: "Higher", hint: "A higher value is better" },
  { value: "lower", label: "Lower", hint: "A lower value is better (e.g. hallucination)" },
  { value: "none", label: "Neither", hint: "Changes are not colored" },
];

/** Which way is better, for coloring changes. Saved for the whole instance. */
export function DirectionSelect({ name, value, disabled }: { name: string; value: ScoreDirection; disabled?: boolean }) {
  const qc = useQueryClient();
  const set = useMutation({
    mutationFn: (d: ScoreDirection) => setScoreDirection(name, d),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["scores"] });
      qc.invalidateQueries({ queryKey: ["score", name] });
      qc.invalidateQueries({ queryKey: ["experiments"] });
      qc.invalidateQueries({ queryKey: ["experiment"] });
    },
  });
  const viewer = useRole() === "viewer";
  if (disabled) return <span className="text-muted">—</span>;
  if (viewer) return <span className="text-muted">{DIRECTIONS.find((d) => d.value === value)?.label ?? value}</span>;
  return (
    <Select
      ariaLabel={`Which way is better for ${name}`}
      value={value}
      onChange={(v) => set.mutate(v as ScoreDirection)}
      options={DIRECTIONS.map((d) => ({ value: d.value, label: d.label, hint: d.hint }))}
      className="h-6 min-w-24 text-[12px]"
    />
  );
}

/** True and false: the first two categorical slots, not good/bad colors (false may be the good answer). */
const BOOL_SERIES: ChartSeries[] = [
  { label: "True", color: "var(--cat-1)" },
  { label: "False", color: "var(--cat-2)" },
];

const shareText = (yes: number, no: number) => (yes + no ? `${Math.round((yes / (yes + no)) * 100)}%` : "—");

/** Up to 8 label colors (validated slots), then the rest as "other". */
const CAT = Array.from({ length: 8 }, (_, i) => `var(--cat-${i + 1})`);

export function ScorePage() {
  const { name = "" } = useParams();
  const { params, service, range, setRange } = useWindow();
  const { data, error } = useQuery({
    queryKey: ["score", name, range, service],
    queryFn: () => getScore(name, range, service),
    refetchInterval: useLiveInterval(10_000),
    placeholderData: keepPreviousData,
    retry: (n, err) => !(err instanceof ApiError && err.status === 404) && n < 2,
  });
  const back = `/scores${params.toString() ? `?${params}` : ""}`;
  return (
    <>
      <TopBar>
        <Link to={back} className="inline-flex items-center gap-1.5 text-muted hover:text-foreground">
          <ArrowLeft className="size-3.5" />
          <span className="hidden md:inline">Scores</span>
        </Link>
        <ChevronRight className="hidden size-3.5 text-muted/60 md:block" />
        <span className="min-w-16 truncate font-mono font-semibold" title={name}>
          {name}
        </span>
        <RangePicker value={range} onChange={setRange} />
      </TopBar>
      <div className="min-h-0 flex-1 overflow-auto">
        {error ? (
          <div className="p-6 text-[13px] text-muted">
            {error instanceof ApiError && error.status === 404 ? `No ${name} scores in this window.` : `Could not load the score: ${error.message}`}
          </div>
        ) : !data ? (
          <div className="p-6 text-[13px] text-muted">Loading…</div>
        ) : (
          <ScoreView d={data} range={range} service={service} />
        )}
      </div>
    </>
  );
}

function ScoreView({ d, range, service }: { d: ScoreDetail; range: StatsRange; service?: string }) {
  const traces = (extra: Record<string, string> = {}) => {
    const q = new URLSearchParams({ ...conditionParams({ name: d.name }), ...extra });
    if (service) q.set("service", service);
    return `/traces?${q}`;
  };
  const prevLabel = RANGES.find((r) => r.value === range)!.previous;
  const labelTotal = d.labels.reduce((a, l) => a + l.count, 0) + d.other_labels;
  const shown = d.labels.slice(0, CAT.length);
  const labelSeries: ChartSeries[] = [
    ...shown.map((l, i) => ({ label: l.label, color: CAT[i] })),
    ...(d.labels.length > shown.length || d.other_labels > 0 ? [{ label: "other", color: "var(--series-neutral)" }] : []),
  ];
  const labelPoints: ChartPoint[] = d.series.map((b) => {
    const values = shown.map((l) => b.labels[l.label] ?? 0);
    if (labelSeries.length > shown.length) {
      const known = shown.reduce((a, l) => a + (b.labels[l.label] ?? 0), 0);
      const all = Object.values(b.labels).reduce((a, n) => a + n, 0) + b.other;
      values.push(all - known);
    }
    return { t: b.t, values };
  });

  return (
    <div className="mx-auto flex max-w-[1400px] flex-col gap-4 p-4">
      <div className="flex flex-wrap items-center gap-x-6 gap-y-2 rounded-lg border bg-background px-4 py-3 text-[13px]">
        <Stat label="Scores">{d.count.toLocaleString()}</Stat>
        {d.values > 0 && (
          <>
            <Stat label={d.is_bool ? "True" : "Average"}>{d.is_bool ? `${Math.round((d.avg ?? 0) * 100)}%` : formatNumber(d.avg ?? 0)}</Stat>
            <Stat label="Change">
              <Change summary={d} label={prevLabel} />
            </Stat>
            <Stat label="Better">
              <DirectionSelect name={d.name} value={d.direction} />
            </Stat>
          </>
        )}
        <div className="ml-auto flex flex-wrap items-center gap-3 text-[12px]">
          <TraceLink to={traces()}>All scored traces</TraceLink>
          {d.is_bool && <TraceLink to={traces({ eq: "false" })}>The false ones</TraceLink>}
          {d.p10 !== null && <TraceLink to={traces({ lte: String(d.p10) })}>The lowest 10% (≤ {formatNumber(d.p10)})</TraceLink>}
        </div>
      </div>

      {d.values > 0 && d.is_bool && (
        <SeriesCard
          title="True and false"
          series={BOOL_SERIES}
          // A bucket's true count is its average (the share of true) times its values.
          data={d.series.map((b) => {
            const yes = Math.round((b.avg ?? 0) * b.values);
            return { t: b.t, values: [yes, b.values - yes] };
          })}
          range={range}
          bucketNs={d.bucket_ns}
          format={(v) => v.toLocaleString()}
          extra={{ label: "Share of true", value: (p) => shareText(p.values[0], p.values[1]) }}
        />
      )}
      {d.values > 0 && !d.is_bool && (
        <SeriesCard
          title="Average"
          series={[{ label: "Average", color: "var(--accent)" }]}
          data={d.series.map((b) => ({ t: b.t, values: [b.avg ?? 0], present: b.values > 0 }))}
          range={range}
          bucketNs={d.bucket_ns}
          format={formatNumber}
          extra={{ label: "Scores", value: (p) => (p.present ? String(d.series.find((b) => b.t === p.t)?.values ?? 0) : "—") }}
          note="A bucket without scores has no bar; an average of 0 shows as a line on the zero axis."
        />
      )}
      {d.labels.length > 0 && (
        <div className="grid grid-cols-1 items-start gap-4 xl:grid-cols-3">
          <SeriesCard
            className="xl:col-span-2"
            title="Labels"
            series={labelSeries}
            data={labelPoints}
            range={range}
            bucketNs={d.bucket_ns}
            format={(v) => v.toLocaleString()}
          />
          <Card title="Distribution">
            <table className={tableCls}>
              <tbody className="tabular">
                {d.labels.map((l, i) => (
                  <tr key={l.label} className="border-t first:border-t-0">
                    <td className={cn(td, nameCell)}>
                      <Link to={traces({ label: l.label })} className="inline-flex max-w-full items-center gap-1.5 hover:underline" title={`Open the traces labeled ${l.label}`}>
                        <span className="size-2 shrink-0 rounded-sm" style={{ background: CAT[i] ?? "var(--series-neutral)" }} />
                        <span className="truncate">{l.label}</span>
                      </Link>
                    </td>
                    <td className={cn(td, "text-right")}>{l.count.toLocaleString()}</td>
                    <td className={cn(td, "text-right text-muted")}>{Math.round((l.count / labelTotal) * 100)}%</td>
                  </tr>
                ))}
                {d.other_labels > 0 && (
                  <tr className="border-t text-muted">
                    <td className={td}>other labels</td>
                    <td className={cn(td, "text-right")}>{d.other_labels.toLocaleString()}</td>
                    <td className={cn(td, "text-right")}>{Math.round((d.other_labels / labelTotal) * 100)}%</td>
                  </tr>
                )}
              </tbody>
            </table>
          </Card>
        </div>
      )}
    </div>
  );
}

export function Stat({ label, children }: { label: string; children: ReactNode }) {
  return (
    <span className="inline-flex items-center gap-2">
      <span className="text-muted">{label}</span>
      <span className="font-medium tabular">{children}</span>
    </span>
  );
}

export function TraceLink({ to, children }: { to: string; children: ReactNode }) {
  return (
    <Link to={to} className="inline-flex items-center gap-1 text-accent hover:underline">
      {children}
      <ArrowRight className="size-3" />
    </Link>
  );
}

function SeriesCard(props: {
  title: string;
  series: ChartSeries[];
  data: ChartPoint[];
  range: StatsRange;
  bucketNs: number;
  format: (v: number) => string;
  /** One more column in the table and line in the tooltip, computed from a point. */
  extra?: { label: string; value: (p: ChartPoint) => string };
  note?: string;
  className?: string;
}) {
  const extra = props.extra;
  const [view, setView] = useState<"chart" | "table">("chart");
  return (
    <Card
      className={props.className}
      title={props.title}
      right={
        <>
          {props.series.length > 1 && <Legend series={props.series} className="hidden flex-wrap md:flex" />}
          <ViewToggle value={view} onChange={setView} />
        </>
      }
    >
      <div className="p-2">
        {view === "chart" ? (
          <BarChart
            data={props.data}
            series={props.series}
            range={props.range}
            bucketNs={props.bucketNs}
            format={props.format}
            tipExtra={
              extra &&
              ((p) => (
                <div className="mt-1 flex justify-between gap-3 border-t pt-1">
                  <span className="text-muted">{extra.label}</span>
                  <span className="tabular">{extra.value(p)}</span>
                </div>
              ))
            }
          />
        ) : (
          <div className="h-[168px] overflow-auto">
            <table className={tableCls}>
              <thead className="sticky top-0 bg-background text-muted">
                <tr>
                  <th className="px-2 py-1 text-left font-normal">Time</th>
                  {props.series.map((s) => (
                    <th key={s.label} className="px-2 py-1 text-right font-normal">
                      {s.label}
                    </th>
                  ))}
                  {extra && <th className="px-2 py-1 text-right font-normal">{extra.label}</th>}
                </tr>
              </thead>
              <tbody className="tabular">
                {[...props.data].reverse().map((p) => (
                  <tr key={p.t} className="border-t">
                    <td className="px-2 py-1 text-muted">{rowTime(p.t, props.bucketNs)}</td>
                    {p.values.map((v, k) => (
                      <td key={k} className="px-2 py-1 text-right">
                        {p.present === false ? "—" : props.format(v)}
                      </td>
                    ))}
                    {extra && <td className="px-2 py-1 text-right text-muted">{extra.value(p)}</td>}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {props.note && view === "chart" && <p className="px-1 pt-1 text-[11px] text-muted">{props.note}</p>}
      </div>
    </Card>
  );
}

/**
 * Scores exist, but none on traces started in this window: say so, and offer
 * the longer windows, instead of the first-score instructions.
 */
function NoneInWindow({ range, onRange, service }: { range: StatsRange; onRange: (r: StatsRange) => void; service?: string }) {
  const i = RANGES.findIndex((r) => r.value === range);
  const longer = RANGES.slice(i + 1);
  return (
    <div className="mx-auto max-w-md p-10 text-center">
      <h2 className="text-[15px] font-medium">No scores in the last {RANGES[i].label}</h2>
      <p className="mt-2 text-[13px] text-muted">
        A score counts in the window its trace started in{service ? <>, here for the project {service}</> : null}.{" "}
        {longer.length > 0 ? "The scores you sent are on older traces." : "The scores you sent are on traces older than 30 days."}
      </p>
      {longer.length > 0 && (
        <div className="mt-4 flex justify-center gap-2">
          {longer.map((r) => (
            <button
              key={r.value}
              onClick={() => onRange(r.value)}
              className="h-7 cursor-pointer rounded-md border px-3 text-[13px] hover:bg-surface-2"
            >
              Last {r.label}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

/** How to send a first score. */
function NoScores() {
  const origin = window.location.origin;
  const authOn = !!useAuth().data?.enabled;
  const code = `${sdkRegister(origin, authOn)}

# Inside the traced call: on the trace being recorded.
symod.score("has_sources", "Source:" in answer)

# Later, e.g. when the user answers: keep the trace ID.
trace_id = symod.current_trace_id()
symod.score("user_feedback", False, source="human", trace_id=trace_id)`;
  return (
    <div className="flex items-start justify-center p-8">
      <div className="w-full max-w-2xl pt-6">
        <div className="mb-5 flex items-center gap-3">
          <span className="flex size-10 items-center justify-center rounded-xl bg-accent-soft text-accent">
            <Gauge className="size-5" />
          </span>
          <div>
            <h1 className="text-lg font-semibold">No scores in this window</h1>
            <p className="text-[13px] text-muted">
              A score is a mark your code puts on a trace: a user's thumbs down, a check, a test result.
            </p>
          </div>
        </div>
        <div className="overflow-hidden rounded-lg border">
          <Code text={SDK_INSTALL} prompt />
          <Code text={code} />
        </div>
        <AuthNote />
        <p className="mt-4 text-[13px] text-muted">
          A score has a value (a number or true/false), a <code className="font-mono text-foreground">label</code>, or both, and an optional{" "}
          <code className="font-mono text-foreground">explanation</code>. Sending the same name again on the same trace replaces it.
        </p>
        <p className="mt-2 text-[12px] text-muted">
          <DocsLink anchor="scores">Another language</DocsLink>: <code className="font-mono">POST {origin}/v1/scores</code>.
        </p>
      </div>
    </div>
  );
}
