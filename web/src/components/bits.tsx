// Small shared display pieces: kind badges, status, copy button, truncation badge.
import { AlertCircle, Check, Copy, Scissors } from "lucide-react";
import { useState } from "react";
import type { Status } from "@/lib/api";
import { kindStyle } from "@/lib/kinds";
import { cn, formatBytes, formatCost } from "@/lib/utils";
import { Tooltip } from "./ui/tooltip";

/** Kind shown as icon + label: color is never the only cue. */
export function KindBadge({ kind, compact = false, className }: { kind: string; compact?: boolean; className?: string }) {
  const k = kindStyle(kind);
  const Icon = k.icon;
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1 rounded px-1.5 py-0.5 text-[11px] font-medium",
        k.soft,
        k.text,
        className,
      )}
    >
      <Icon className="size-3" strokeWidth={2.25} />
      {!compact && k.label}
    </span>
  );
}

export function KindIcon({ kind, className }: { kind: string; className?: string }) {
  const k = kindStyle(kind);
  const Icon = k.icon;
  return (
    // relative: keeps the sr-only label (absolute) inside its row. Without it, a long list makes the whole page scroll.
    <span className={cn("relative inline-flex size-5 shrink-0 items-center justify-center rounded", k.soft, k.text, className)} title={k.label}>
      <Icon className="size-3" strokeWidth={2.25} />
      <span className="sr-only">{k.label}</span>
    </span>
  );
}

/** Errors are loud; OK stays calm (no color). */
export function StatusCell({ status, message }: { status: Status; message?: string }) {
  if (status !== "error") return <span className="text-muted">—</span>;
  return (
    <Tooltip content={message}>
      <span className="inline-flex items-center gap-1 font-medium text-danger">
        <AlertCircle className="size-3.5" />
        Error
      </span>
    </Tooltip>
  );
}

export function CopyButton({ text, className, label = "Copy" }: { text: string; className?: string; label?: string }) {
  const [done, setDone] = useState(false);
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      onClick={(e) => {
        e.stopPropagation();
        navigator.clipboard?.writeText(text).then(() => {
          setDone(true);
          setTimeout(() => setDone(false), 1200);
        });
      }}
      className={cn(
        "inline-flex size-6 cursor-pointer items-center justify-center rounded text-muted transition-colors hover:bg-surface-2 hover:text-foreground",
        className,
      )}
    >
      {done ? <Check className="size-3.5 text-accent" /> : <Copy className="size-3.5" />}
    </button>
  );
}

export function TruncatedBadge({ size }: { size: number }) {
  return (
    <Tooltip content={`Stored up to 1 MB. The original was ${formatBytes(size)}.`}>
      <span className="inline-flex items-center gap-1 rounded bg-kind-tool/15 px-1.5 py-0.5 text-[11px] font-medium text-kind-tool">
        <Scissors className="size-3" />
        truncated · {formatBytes(size)}
      </span>
    </Tooltip>
  );
}

export function Kbd({ children }: { children: string }) {
  return (
    <kbd className="rounded border bg-surface px-1 font-mono text-[10px] leading-4 text-muted">{children}</kbd>
  );
}

/** Cost with the same conventions as the trace list: "?" no price, "+" partly priced, "$0" free. */
export function CostText({ cost, unpriced, hasTokens }: { cost: number; unpriced: number; hasTokens: boolean }) {
  if (!cost && !unpriced) return hasTokens ? <span className="tabular">$0</span> : <span className="text-muted">—</span>;
  if (!cost)
    return (
      <Tooltip content="No price for this model. Add it with SYMOD_PRICES.">
        <span className="text-muted">?</span>
      </Tooltip>
    );
  return (
    <Tooltip content={unpriced ? `${unpriced} span(s) without a price are not included` : undefined}>
      <span className="tabular">
        {formatCost(cost)}
        {unpriced > 0 && <span className="text-muted">+</span>}
      </span>
    </Tooltip>
  );
}
