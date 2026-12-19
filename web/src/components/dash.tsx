// Pieces shared by the dashboard and the Scores page.
import type { ReactNode } from "react";
import type { StatsRange } from "@/lib/api";
import { cn } from "@/lib/utils";

export const RANGES: { value: StatsRange; label: string; previous: string }[] = [
  { value: "24h", label: "24 hours", previous: "previous 24h" },
  { value: "7d", label: "7 days", previous: "previous 7 days" },
  { value: "30d", label: "30 days", previous: "previous 30 days" },
  // On narrow screens the value itself is the label: 24h, 7d, 30d.
];

export function RangePicker({ value, onChange }: { value: StatsRange; onChange: (r: StatsRange) => void }) {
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

export function Card({ title, right, children, className }: { title: ReactNode; right?: ReactNode; children: ReactNode; className?: string }) {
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

export function ViewToggle({ value, onChange }: { value: "chart" | "table"; onChange: (v: "chart" | "table") => void }) {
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

export const rowTime = (ns: number, bucketNs: number) =>
  new Intl.DateTimeFormat(undefined, bucketNs >= 86400e9 ? { weekday: "short", month: "short", day: "numeric" } : { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }).format(
    new Date(ns / 1e6),
  );

export const th = "px-3 py-1.5 font-normal";

/** Rows stay on one line; the card scrolls sideways when it is too narrow. */
export const tableCls = "w-full text-[12px] whitespace-nowrap";

/** The name column takes the space left and cuts long names. */
export const nameCell = "w-full max-w-0 truncate";

export const td = "px-3 py-1.5";

export function Empty({ children }: { children: ReactNode }) {
  return <div className="px-3 py-6 text-center text-[12px] text-muted">{children}</div>;
}
