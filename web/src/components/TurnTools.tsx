import { useQuery } from "@tanstack/react-query";
import { AlertCircle, ArrowUpRight, ChevronRight, Loader2, Sparkles, Wrench } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";
import { getTrace, type Span, type Turn, type TurnTool } from "@/lib/api";
import { cn, formatDuration, tryParseJSON } from "@/lib/utils";
import { InlineArgs } from "./Content";

/** Tools named on the closed line. Failed ones are named even past this, so "+N more" never hides an error. */
const NAMES_MAX = 4;

/** The line cuts the result to its width; this only keeps huge ones out of the page. */
const RESULT_MAX = 300;

/**
 * What the agent did between the question and the answer: one line with the
 * tools by name. It opens to one line per call.
 */
export function TurnTools({ turn, linkState }: { turn: Turn; linkState: unknown }) {
  const [open, setOpen] = useState(false);
  if (turn.tools.length === 0) return null;

  const groups = new Map<string, { calls: number; errors: number }>();
  for (const t of turn.tools) {
    const g = groups.get(t.name) ?? { calls: 0, errors: 0 };
    g.calls++;
    if (t.status === "error") g.errors++;
    groups.set(t.name, g);
  }
  const named = [...groups].filter(([, g], i) => i < NAMES_MAX || g.errors > 0);
  const more = groups.size - named.length;

  return (
    <div className="rounded-lg border">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className="flex w-full cursor-pointer items-center gap-2 rounded-lg px-3 py-1.5 text-left text-[12px] hover:bg-surface-2/60"
      >
        <ChevronRight className={cn("size-3.5 shrink-0 text-muted transition-transform", open && "rotate-90")} />
        <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1">
          {named.map(([name, g]) => (
            <span key={name} className="inline-flex min-w-0 items-center gap-1.5">
              <Wrench className="size-3 shrink-0 text-kind-tool" />
              <span className="truncate font-mono">{name}</span>
              {g.calls > 1 && <span className="text-muted tabular">×{g.calls}</span>}
              {g.errors > 0 && (
                <span className="inline-flex shrink-0 items-center gap-1 font-medium text-danger">
                  <AlertCircle className="size-3" />
                  {g.calls === 1 ? "failed" : `${g.errors} failed`}
                </span>
              )}
            </span>
          ))}
          {more > 0 && <span className="text-muted tabular">+{more} more</span>}
        </span>
        {turn.llm_count > 0 && (
          <span className="inline-flex shrink-0 items-center gap-1.5 text-muted tabular">
            <Sparkles className="size-3 text-kind-llm" />
            {turn.llm_count === 1 ? "1 LLM call" : `${turn.llm_count} LLM calls`}
          </span>
        )}
      </button>
      {open && <Calls turn={turn} linkState={linkState} />}
    </div>
  );
}

/** The calls in order. Arguments and results come from the trace, loaded when the line opens. */
function Calls({ turn, linkState }: { turn: Turn; linkState: unknown }) {
  const trace = useQuery({
    // span_count: load again when a live trace grows.
    queryKey: ["turn-tools", turn.trace_id, turn.span_count],
    queryFn: () => getTrace(turn.trace_id),
    select: (d) => new Map(d.spans.filter((s) => s.kind === "tool").map((s) => [s.span_id, s])),
  });
  return (
    <div className="flex flex-col gap-1 border-t p-1">
      {trace.isPending && (
        <span className="inline-flex h-7 items-center gap-2 px-2 text-[12px] text-muted">
          <Loader2 className="size-3.5 animate-spin" />
          Loading the calls…
        </span>
      )}
      {trace.isError && <span className="px-2 py-1 text-[12px] text-danger">Could not load the arguments and results: {trace.error.message}</span>}
      {!trace.isPending && (
        <ol>
          {turn.tools.map((t, i) => (
            <Call key={t.span_id} n={i + 1} tool={t} span={trace.data?.get(t.span_id)} traceId={turn.trace_id} linkState={linkState} />
          ))}
        </ol>
      )}
      {turn.tool_count > turn.tools.length && (
        <p className="px-2 pb-1 text-[12px] text-muted">
          Showing the first {turn.tools.length} of {turn.tool_count} calls.
        </p>
      )}
    </div>
  );
}

/** One line per call, a link to its span in the trace: name(args) → result, or the error. */
function Call({ n, tool, span, traceId, linkState }: { n: number; tool: TurnTool; span?: Span; traceId: string; linkState: unknown }) {
  const failed = tool.status === "error";
  const args = tryParseJSON(span?.payload.input);
  const result = failed ? span?.status_message || "Failed" : resultText(span?.payload.output);
  return (
    <li>
      <Link
        to={`/traces/${traceId}?span=${encodeURIComponent(tool.span_id)}`}
        state={linkState}
        title="Open this step in the trace"
        className="group flex h-7 items-center gap-2 rounded-md px-2 text-[12px] hover:bg-surface-2/60"
      >
        <span className="w-5 shrink-0 text-right text-muted tabular">{n}</span>
        {/* Long arguments are cut, not the tool name, and leave room for the result. */}
        <span className="flex max-w-[60%] min-w-0 shrink-0 items-baseline font-mono">
          <span className="max-w-56 shrink-0 truncate font-medium text-kind-tool">{tool.name}</span>
          <span className="text-muted">(</span>
          {args === undefined ? <span className="truncate">{span?.payload.input}</span> : <InlineArgs value={args} />}
          <span className="text-muted">)</span>
        </span>
        <span className={cn("flex min-w-0 flex-1 items-center gap-1.5 font-mono", failed && "text-danger")}>
          {result && (
            <>
              {failed ? <AlertCircle className="size-3 shrink-0" /> : <span className="shrink-0 text-muted">→</span>}
              <span className="truncate">{result}</span>
            </>
          )}
        </span>
        <span className="shrink-0 text-muted tabular">{formatDuration(tool.end_ns - tool.start_ns)}</span>
        <ArrowUpRight className="size-3 shrink-0 text-muted group-hover:text-accent" />
      </Link>
    </li>
  );
}

/** A tool's result as one line of text. */
function resultText(output?: string): string | undefined {
  if (!output) return undefined;
  const text = toolMessageText(tryParseJSON(output)) ?? output;
  return text.slice(0, RESULT_MAX).replace(/\s+/g, " ").trim();
}

/**
 * The text of a LangChain tool message, which wraps the tool's result:
 * {"type": "tool", "data": {"content": …}}, or the same without "data".
 * The content is a string or a list of blocks. Undefined for anything else.
 */
function toolMessageText(json: unknown): string | undefined {
  if (!isRecord(json) || json.type !== "tool") return undefined;
  const content = isRecord(json.data) ? json.data.content : json.content;
  if (typeof content === "string") return content;
  if (!Array.isArray(content)) return undefined;
  const texts = content.map((b) => (typeof b === "string" ? b : isRecord(b) && typeof b.text === "string" ? b.text : undefined));
  // A block that is not text (an image): show the raw result rather than hide it.
  return texts.length > 0 && texts.every((t) => t !== undefined) ? texts.join(" ") : undefined;
}

const isRecord = (v: unknown): v is Record<string, unknown> => v !== null && typeof v === "object" && !Array.isArray(v);
