import { useNavigate } from "react-router";
import type { Score } from "@/lib/api";
import { conditionParams, formatValue, sameAs, SOURCE_LABEL } from "@/lib/scores";
import { cn } from "@/lib/utils";
import { Tooltip } from "./ui/tooltip";

/**
 * Scores as chips: name, then value and label. Hover shows the explanation
 * and who scored; a click opens the traces with the same value.
 */
export function ScoreChips({
  scores,
  service,
  className,
  link = true,
}: {
  scores: Score[];
  service?: string | null;
  className?: string;
  /** False for scores that are not on traces (an experiment's): no click. */
  link?: boolean;
}) {
  const navigate = useNavigate();
  if (scores.length === 0) return null;
  const open = (s: Score) => {
    const q = new URLSearchParams(conditionParams(sameAs(s)));
    if (service) q.set("service", service);
    navigate(`/traces?${q}`);
  };
  return (
    <div className={cn("flex flex-wrap items-center gap-1.5", className)}>
      {scores.map((s) => (
        <Tooltip
          key={`${s.span_id ?? ""}/${s.name}`}
          content={
            <div className="flex flex-col gap-1 py-0.5">
              {s.explanation && <span className="whitespace-pre-wrap">{s.explanation}</span>}
              <span className="text-muted">
                Scored by {SOURCE_LABEL[s.source]}.{link && ` Click for the traces with the same ${s.value !== undefined ? "value" : "label"}.`}
              </span>
            </div>
          }
        >
          <button
            onClick={link ? () => open(s) : undefined}
            className={cn(
              "inline-flex h-6 max-w-72 items-center gap-1.5 rounded-md border bg-background px-2 text-[12px]",
              link ? "cursor-pointer hover:bg-surface-2" : "cursor-default",
            )}
          >
            <span className="truncate text-muted">{s.name}</span>
            {s.value !== undefined && (
              <span className={cn("font-medium tabular", typeof s.value === "boolean" && "font-mono")}>{formatValue(s.value)}</span>
            )}
            {s.label && <span className="truncate font-medium">{s.label}</span>}
            {s.explanation && <span className="size-1 shrink-0 rounded-full bg-muted" aria-label="Has an explanation" />}
          </button>
        </Tooltip>
      ))}
    </div>
  );
}
