import { useEffect, useRef, useState } from "react";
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
  /** One value per series, stacked bottom-up in series order. */
  values: number[];
}

interface Props {
  data: ChartPoint[];
  series: ChartSeries[];
  range: StatsRange;
  bucketNs: number;
  format: (v: number) => string;
  height?: number;
}

const M = { top: 8, right: 4, bottom: 20 };
/** Width of one character of the 10 px axis labels (tabular digits), with some margin. */
const CHAR_W = 6.5;
const GAP = 2; // surface gap between stacked segments

/** Stacked bar chart over time, plain SVG. Hover shows the bucket's values. */
export function BarChart({ data, series, range, bucketNs, format, height = 168 }: Props) {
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
  const { max, ticks } = niceScale(Math.max(0, ...totals));
  // The left margin fits the longest value label, such as $0.0025 or 1.5M.
  const left = Math.ceil(Math.max(28, ...ticks.map((t) => format(t).length * CHAR_W + 8)));
  const plotW = Math.max(0, width - left - M.right);
  const plotH = height - M.top - M.bottom;
  const band = data.length ? plotW / data.length : 0;
  const barW = Math.max(2, Math.min(band * 0.64, 28));
  const y = (v: number) => M.top + plotH - (v / max) * plotH;
  const labelEvery = Math.max(1, Math.ceil(56 / Math.max(band, 1)));
  const empty = totals.every((t) => t === 0);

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
            return (
              <g key={d.t}>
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

/** A max rounded up to a nice step, with 4 gridlines. */
function niceScale(v: number): { max: number; ticks: number[] } {
  if (v <= 0) return { max: 1, ticks: [0] };
  const raw = v / 4;
  const p = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * p).find((s) => s >= raw)!;
  const ticks = [0, 1, 2, 3, 4].map((i) => +(i * step).toPrecision(6));
  return { max: step * 4, ticks };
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
