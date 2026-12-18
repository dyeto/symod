import { useEffect, useRef, useState, type ReactNode } from "react";
import type { StatsRange } from "@/lib/api";
import { cn } from "@/lib/utils";

export interface ChartSeries {
  label: string;
  /** CSS color, usually a var(--series-*) token. */
  color: string;
}

export interface ChartPoint {
  /** Bucket start, ns. */
  t: number;
  /** One value per series, stacked bottom-up in series order. A single series may be negative. */
  values: number[];
  /** The bucket has data even if its values are 0: a thin mark is drawn on the zero line. */
  present?: boolean;
}

interface Props {
  data: ChartPoint[];
  series: ChartSeries[];
  range: StatsRange;
  bucketNs: number;
  format: (v: number) => string;
  height?: number;
  /** More lines in the hover tooltip, under the values. */
  tipExtra?: (p: ChartPoint) => ReactNode;
}

const M = { top: 8, right: 4, bottom: 20 };
/** Width of one character of the 10 px axis labels (tabular digits), with some margin. */
const CHAR_W = 6.5;
const GAP = 2; // surface gap between stacked segments

/** Stacked bar chart over time, plain SVG. Hover shows the bucket's values. */
export function BarChart({ data, series, range, bucketNs, format, height = 168, tipExtra }: Props) {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const [hover, setHover] = useState<number | null>(null);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const ro = new ResizeObserver(([e]) => setWidth(Math.floor(e.contentRect.width)));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const totals = data.map((d) => d.values.reduce((a, b) => a + b, 0));
  const { min, max, ticks } = niceScale(Math.min(0, ...totals), Math.max(0, ...totals));
  // The left margin fits the longest value label, such as $0.0025 or 1.5M.
  const left = Math.ceil(Math.max(28, ...ticks.map((t) => format(t).length * CHAR_W + 8)));
  const plotW = Math.max(0, width - left - M.right);
  const plotH = height - M.top - M.bottom;
  const band = data.length ? plotW / data.length : 0;
  const barW = Math.max(2, Math.min(band * 0.64, 28));
  const y = (v: number) => M.top + plotH - ((v - min) / (max - min)) * plotH;
  const labelEvery = Math.max(1, Math.ceil(56 / Math.max(band, 1)));
  const empty = data.every((d, i) => totals[i] === 0 && !d.present);

  const hovered = hover !== null ? data[hover] : undefined;
  const tipLeft = hover !== null ? left + hover * band + band / 2 : 0;

  return (
    <div ref={ref} className="relative" style={{ height }} onMouseLeave={() => setHover(null)}>
      {width > 0 && (
        <svg width={width} height={height} className="block" role="img" aria-label="Bar chart; use the table view for values">
          {ticks.map((t) => (
            <g key={t}>
              <line x1={left} x2={width - M.right} y1={y(t)} y2={y(t)} stroke={t === 0 ? "var(--border)" : "var(--grid)"} />
              <text x={left - 6} y={y(t)} dy="0.32em" textAnchor="end" className="fill-muted text-[10px] tabular">
                {format(t)}
              </text>
            </g>
          ))}
          {hover !== null && <rect x={left + hover * band} y={M.top} width={band} height={plotH} className="fill-surface-2" />}
          {data.map((d, i) => {
            const x = left + i * band + (band - barW) / 2;
            let base = 0;
            const segs = d.values.map((v, k) => ({ v, k })).filter((s) => s.v > 0);
            const neg = d.values.length === 1 && d.values[0] < 0 ? d.values[0] : 0;
            const negH = neg ? y(neg) - y(0) : 0;
            // A bucket with data but a bar too small to see gets a mark on the zero line.
            const mark = d.present && segs.every((sg) => y(0) - y(sg.v) < 2) && negH < 2;
            return (
              <g key={d.t}>
                {negH >= 0.5 && <path d={barPathDown(x, y(0), barW, negH, Math.min(4, barW / 2, negH))} fill={series[0].color} />}
                {mark && <rect x={x} y={y(0) - 1} width={barW} height={2} rx={1} fill={series[0].color} />}
                {segs.map((s, j) => {
                  const y0 = y(base);
                  base += s.v;
                  const y1 = y(base);
                  // Leave a surface gap below every segment but the first.
                  const bottom = j > 0 ? y0 - GAP : y0;
                  const h = bottom - y1;
                  if (h <= 0.5) return null;
                  const top = j === segs.length - 1;
                  return <path key={s.k} d={barPath(x, y1, barW, h, top ? Math.min(4, barW / 2, h) : 0)} fill={series[s.k].color} />;
                })}
                {i % labelEvery === 0 && (
                  <text x={left + i * band + band / 2} y={height - 5} textAnchor="middle" className="fill-muted text-[10px]">
                    {tickLabel(d.t, range)}
                  </text>
                )}
                <rect
                  x={left + i * band}
                  y={M.top}
                  width={band}
                  height={plotH}
                  fill="transparent"
                  onMouseEnter={() => setHover(i)}
                />
              </g>
            );
          })}
          {empty && (
            <text x={left + plotW / 2} y={M.top + plotH / 2} textAnchor="middle" className="fill-muted text-[12px]">
              No data in this window
            </text>
          )}
        </svg>
      )}
      {hovered && (
        <div
          className="pointer-events-none absolute top-1 z-10 min-w-36 rounded-md border bg-background px-2.5 py-2 text-[12px] shadow-lg"
          style={{
            left: tipLeft,
            transform: `translateX(${tipLeft > width / 2 ? "calc(-100% - 12px)" : "12px"})`,
          }}
        >
          <div className="mb-1 font-medium">{bucketLabel(hovered.t, bucketNs)}</div>
          {series.map((s, k) => (
            <div key={s.label} className="flex items-center gap-2">
              <span className="size-2 shrink-0 rounded-sm" style={{ background: s.color }} />
              <span className="flex-1 text-muted">{s.label}</span>
              <span className="tabular">{format(hovered.values[k])}</span>
            </div>
          ))}
          {series.length > 1 && (
            <div className="mt-1 flex justify-between border-t pt-1">
              <span className="text-muted">Total</span>
              <span className="tabular">{format(hovered.values.reduce((a, b) => a + b, 0))}</span>
            </div>
          )}
          {tipExtra?.(hovered)}
        </div>
      )}
    </div>
  );
}

/** Legend for a chart with two or more series. */
export function Legend({ series, className }: { series: ChartSeries[]; className?: string }) {
  return (
    <div className={cn("flex items-center gap-3 text-[11px] text-muted", className)}>
      {series.map((s) => (
        <span key={s.label} className="inline-flex items-center gap-1.5">
          <span className="size-2 rounded-sm" style={{ background: s.color }} />
          {s.label}
        </span>
      ))}
    </div>
  );
}

/** A bar with only its top corners rounded, anchored on the baseline. */
function barPath(x: number, y: number, w: number, h: number, r: number): string {
  if (r <= 0) return `M${x},${y}h${w}v${h}h${-w}Z`;
  return `M${x},${y + h}V${y + r}Q${x},${y} ${x + r},${y}H${x + w - r}Q${x + w},${y} ${x + w},${y + r}V${y + h}Z`;
}

/** A bar hanging from the zero line, with only its bottom corners rounded. */
function barPathDown(x: number, y: number, w: number, h: number, r: number): string {
  return `M${x},${y}V${y + h - r}Q${x},${y + h} ${x + r},${y + h}H${x + w - r}Q${x + w},${y + h} ${x + w},${y + h - r}V${y}Z`;
}

/**
 * Bounds rounded out to a nice step, with gridlines on the steps. From 0 up
 * (the usual case), always 4 steps; with negative values, as many as needed.
 */
function niceScale(lo: number, hi: number): { min: number; max: number; ticks: number[] } {
  if (hi - lo <= 0) return { min: 0, max: 1, ticks: [0] };
  const raw = (hi - lo) / 4;
  const p = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * p).find((s) => s >= raw)!;
  const min = lo < 0 ? Math.floor(lo / step) * step : 0;
  const max = lo < 0 ? Math.max(Math.ceil(hi / step) * step, min + step) : step * 4;
  const ticks: number[] = [];
  for (let t = min; t <= max + step / 2; t += step) ticks.push(+t.toPrecision(6));
  return { min, max, ticks };
}

const hourFmt = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" });
const dayFmt = new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric" });
const weekdayFmt = new Intl.DateTimeFormat(undefined, { weekday: "short", day: "numeric" });
const fullDayFmt = new Intl.DateTimeFormat(undefined, { weekday: "short", month: "short", day: "numeric" });
const fullHourFmt = new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });

function tickLabel(ns: number, range: StatsRange): string {
  const d = new Date(ns / 1e6);
  if (range === "24h") return hourFmt.format(d);
  if (range === "7d") return weekdayFmt.format(d);
  return dayFmt.format(d);
}

function bucketLabel(ns: number, bucketNs: number): string {
  const d = new Date(ns / 1e6);
  if (bucketNs >= 86400e9) return fullDayFmt.format(d);
  return `${fullHourFmt.format(d)} – ${hourFmt.format(new Date((ns + bucketNs) / 1e6))}`;
}
