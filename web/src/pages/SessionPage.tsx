import { useQuery } from "@tanstack/react-query";
import { AlertCircle, ArrowLeft, ArrowUpRight, ChevronRight, Loader2, MessagesSquare } from "lucide-react";
import { type ReactNode } from "react";
import { Link, useParams, useSearchParams } from "react-router";
import { CopyButton, CostText } from "@/components/bits";
import { LongText } from "@/components/Content";
import { JsonView } from "@/components/JsonView";
import { TopBar } from "@/components/Layout";
import { TurnTools } from "@/components/TurnTools";
import { ApiError, getSession, type SessionSummary, type Turn } from "@/lib/api";
import { useLiveInterval } from "@/lib/prefs";
import { cn, formatAbsolute, formatDuration, formatTokens, tryParseJSON } from "@/lib/utils";

export function SessionPage() {
  const { id = "" } = useParams();
  const [params] = useSearchParams();
  const service = params.get("service");
  const backHref = service ? `/sessions?service=${encodeURIComponent(service)}` : "/sessions";
  const query = useQuery({
    queryKey: ["session", id],
    queryFn: () => getSession(id),
    refetchInterval: useLiveInterval(),
    retry: (n, err) => !(err instanceof ApiError && err.status === 404) && n < 2,
  });

  return (
    <>
      <TopBar>
        <Link to={backHref} className="inline-flex items-center gap-1.5 text-muted hover:text-foreground">
          <ArrowLeft className="size-3.5" />
          Sessions
        </Link>
        <ChevronRight className="size-3.5 text-muted/60" />
        <MessagesSquare className="size-3.5 shrink-0 text-muted" />
        <span className="truncate font-mono font-semibold">{id}</span>
        <CopyButton text={id} className="size-5" label="Copy session ID" />
      </TopBar>
      {query.isPending ? (
        <div className="flex flex-1 items-center justify-center text-muted">
          <Loader2 className="size-5 animate-spin" />
        </div>
      ) : query.isError ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-2 text-[13px]">
          <span className={query.error instanceof ApiError && query.error.status === 404 ? "text-muted" : "text-danger"}>
            {query.error instanceof ApiError && query.error.status === 404 ? "Session not found." : `Could not load session: ${query.error.message}`}
          </span>
          <Link to={backHref} className="text-accent hover:underline">
            Back to sessions
          </Link>
        </div>
      ) : (
        <>
          <Summary session={query.data.session} />
          <div className="flex-1 overflow-auto">
            <ol className="mx-auto flex max-w-3xl flex-col gap-6 px-4 py-6">
              {query.data.turns.map((t, i) => (
                <TurnView key={t.trace_id} turn={t} n={i + 1} sessionId={id} />
              ))}
            </ol>
            {query.data.session.traces > query.data.turns.length && (
              <p className="pb-6 text-center text-[12px] text-muted">
                Showing the first {query.data.turns.length} of {query.data.session.traces} turns.
              </p>
            )}
          </div>
        </>
      )}
    </>
  );
}

function Summary({ session: s }: { session: SessionSummary }) {
  const items: { label: string; value: ReactNode }[] = [
    { label: "Turns", value: s.traces },
    { label: "Duration", value: formatDuration(s.end_ns - s.start_ns) },
    { label: "Started", value: formatAbsolute(s.start_ns) },
    { label: "Tokens", value: s.tokens_in || s.tokens_out ? `${formatTokens(s.tokens_in)} → ${formatTokens(s.tokens_out)}` : "—" },
    { label: "Cost", value: <CostText cost={s.cost} unpriced={s.unpriced} hasTokens={s.tokens_in + s.tokens_out > 0} /> },
    { label: "Project", value: s.service },
  ];
  return (
    <div className="flex shrink-0 flex-wrap items-center gap-x-6 gap-y-1 border-b bg-surface/60 px-4 py-2 text-[12px]">
      {s.errors > 0 && (
        <span className="inline-flex items-center gap-1 font-medium text-danger">
          <AlertCircle className="size-3.5" />
          {s.errors === 1 ? "1 error" : `${s.errors} errors`}
        </span>
      )}
      {items.map((it) => (
        <span key={it.label} className="inline-flex items-baseline gap-1.5">
          <span className="text-muted">{it.label}</span>
          <span className="tabular">{it.value}</span>
        </span>
      ))}
    </div>
  );
}

function TurnView({ turn: t, n, sessionId }: { turn: Turn; n: number; sessionId: string }) {
  // The trace's back link returns here.
  const linkState = { from: `/sessions/${encodeURIComponent(sessionId)}`, label: "Session" };
  return (
    <li className="flex flex-col gap-2">
      <div className="flex items-center gap-x-3 text-[12px] text-muted">
        <span className="font-semibold text-foreground">Turn {n}</span>
        <span className="tabular">{formatAbsolute(t.start_ns)}</span>
        <span className="tabular">{formatDuration(t.end_ns - t.start_ns)}</span>
        {(t.tokens_in > 0 || t.tokens_out > 0) && (
          <span className="tabular">
            {formatTokens(t.tokens_in)} → {formatTokens(t.tokens_out)} tok
          </span>
        )}
        <CostText cost={t.cost} unpriced={t.unpriced} hasTokens={t.tokens_in + t.tokens_out > 0} />
        {t.model && <span className="hidden truncate font-mono sm:inline">{t.model}</span>}
        <div className="flex-1" />
        <Link
          to={`/traces/${t.trace_id}`}
          state={linkState}
          className="inline-flex shrink-0 items-center gap-0.5 font-medium text-accent hover:underline"
        >
          Open trace
          <ArrowUpRight className="size-3.5" />
        </Link>
      </div>
      <Bubble role="user" text={t.input} />
      <TurnTools turn={t} linkState={linkState} />
      {t.error ? (
        <div className="rounded-lg border border-danger/30 bg-danger-soft px-3 py-2 text-[13px]">
          <div className="flex items-center gap-1.5 font-medium text-danger">
            <AlertCircle className="size-3.5" />
            {t.error}
          </div>
          {t.output && <div className="mt-1 whitespace-pre-wrap">{t.output}</div>}
        </div>
      ) : (
        <Bubble role="assistant" text={t.output} />
      )}
    </li>
  );
}

function Bubble({ role, text }: { role: "user" | "assistant"; text: string }) {
  const json = tryParseJSON(text);
  return (
    <div
      className={cn(
        "rounded-lg border px-3 py-2",
        role === "user" ? "ml-auto w-fit max-w-[85%] bg-surface" : "border-accent/25 bg-accent-soft",
      )}
    >
      <div className="mb-1 text-[11px] font-semibold tracking-wide text-muted uppercase">{role}</div>
      {!text ? (
        <span className="text-[13px] text-muted italic">No {role === "user" ? "input" : "output"} recorded</span>
      ) : json !== undefined && typeof json === "object" ? (
        <JsonView value={json} openDepth={1} />
      ) : (
        <div className="text-[13px] leading-relaxed break-words whitespace-pre-wrap">
          <LongText text={text} />
        </div>
      )}
    </div>
  );
}
