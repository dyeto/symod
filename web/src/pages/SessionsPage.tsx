import { useInfiniteQuery } from "@tanstack/react-query";
import { AlertCircle, Loader2, MessagesSquare } from "lucide-react";
import { useEffect, useState } from "react";
import { useNavigate, useSearchParams } from "react-router";
import { CostText } from "@/components/bits";
import { AuthNote, Code, DocsLink } from "@/components/EmptyState";
import { useAuth } from "@/lib/auth";
import { SDK_INSTALL, sdkRegister } from "@/lib/sdk";
import { TopBar } from "@/components/Layout";
import { Button } from "@/components/ui/button";
import { Tooltip } from "@/components/ui/tooltip";
import { listSessions, type SessionSummary } from "@/lib/api";
import { useLiveInterval } from "@/lib/prefs";
import { cn, formatAbsolute, formatDuration, formatRelative, formatTokens } from "@/lib/utils";

export function SessionsPage() {
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const service = params.get("service") ?? "";
  const query = useInfiniteQuery({
    queryKey: ["sessions", service],
    queryFn: ({ pageParam }) => listSessions({ service, cursor: pageParam }),
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor || undefined,
    refetchInterval: useLiveInterval(),
  });
  const sessions = query.data?.pages.flatMap((p) => p.sessions) ?? [];

  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 15_000);
    return () => clearInterval(id);
  }, []);

  const open = (s: SessionSummary) =>
    navigate(`/sessions/${encodeURIComponent(s.session_id)}${service ? `?service=${encodeURIComponent(service)}` : ""}`);

  const cols = [
    { label: "Last activity", className: "w-32" },
    { label: "Session" },
    ...(service ? [] : [{ label: "Project", className: "w-36" }]),
    { label: "Turns", className: "w-20 text-right" },
    { label: "Duration", className: "w-24 text-right" },
    { label: "Tokens", className: "w-28 text-right" },
    { label: "Cost", className: "w-24 text-right" },
    { label: "Errors", className: "w-20" },
  ];

  return (
    <>
      <TopBar>
        <h1 className="font-semibold">Sessions</h1>
        <span className="hidden text-[12px] text-muted md:inline">Traces grouped by session.id, most recent first</span>
      </TopBar>
      {query.isPending ? (
        <div className="flex flex-1 items-center justify-center text-muted">
          <Loader2 className="size-5 animate-spin" />
        </div>
      ) : query.isError ? (
        <div className="flex flex-1 items-center justify-center text-[13px] text-danger">Could not load sessions: {query.error.message}</div>
      ) : sessions.length === 0 ? (
        <NoSessions filtered={!!service} />
      ) : (
        <div className="flex-1 overflow-auto">
          <table className="w-full table-fixed border-collapse text-[13px]">
            <thead className="sticky top-0 z-10 bg-surface">
              <tr className="border-b">
                {cols.map((c) => (
                  <th key={c.label} className={cn("h-8 px-3 text-left text-[11px] font-semibold tracking-wide text-muted uppercase", c.className)}>
                    {c.label}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {sessions.map((s) => (
                <tr
                  key={s.session_id}
                  onClick={() => open(s)}
                  className={cn(
                    "h-9 cursor-pointer border-b border-border/60 hover:bg-surface-2/60",
                    s.errors > 0 && "shadow-[inset_2px_0_0_var(--danger)]",
                  )}
                >
                  <td className="truncate px-3">
                    <Tooltip content={formatAbsolute(s.last_ns)}>
                      <span className="text-muted tabular">{formatRelative(s.last_ns, now)}</span>
                    </Tooltip>
                  </td>
                  <td className="truncate px-3">
                    <span className="flex min-w-0 items-center gap-2">
                      <MessagesSquare className="size-3.5 shrink-0 text-muted" />
                      <span className="truncate font-mono text-[12px]">{s.session_id}</span>
                    </span>
                  </td>
                  {!service && <td className="truncate px-3 text-muted">{s.service}</td>}
                  <td className="px-3 text-right tabular">{s.traces}</td>
                  <td className="px-3 text-right tabular">
                    <Tooltip content={`${formatAbsolute(s.start_ns)} → ${formatAbsolute(s.end_ns)}`}>
                      <span>{formatDuration(s.end_ns - s.start_ns)}</span>
                    </Tooltip>
                  </td>
                  <td className="px-3 text-right tabular">
                    {s.tokens_in || s.tokens_out ? (
                      <>
                        {formatTokens(s.tokens_in)} <span className="text-muted">→</span> {formatTokens(s.tokens_out)}
                      </>
                    ) : (
                      <span className="text-muted">—</span>
                    )}
                  </td>
                  <td className="px-3 text-right">
                    <CostText cost={s.cost} unpriced={s.unpriced} hasTokens={s.tokens_in + s.tokens_out > 0} />
                  </td>
                  <td className="px-3">
                    {s.errors > 0 ? (
                      <span className="inline-flex items-center gap-1 font-medium text-danger tabular">
                        <AlertCircle className="size-3.5" />
                        {s.errors}
                      </span>
                    ) : (
                      <span className="text-muted">—</span>
                    )}
                  </td>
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

function NoSessions({ filtered }: { filtered: boolean }) {
  const origin = window.location.origin;
  const authOn = !!useAuth().data?.enabled;
  if (filtered) return <div className="p-10 text-center text-[13px] text-muted">No sessions in this project.</div>;
  const code = `${sdkRegister(origin, authOn)}

# Pass the same conversation ID on every turn.
agent.invoke(
    {"messages": [...]},
    config={"metadata": {"session_id": conversation_id}},
)`;
  return (
    <div className="flex flex-1 items-start justify-center overflow-auto p-8">
      <div className="w-full max-w-2xl pt-10">
        <div className="mb-6 flex items-center gap-3">
          <span className="flex size-10 items-center justify-center rounded-xl bg-accent-soft text-accent">
            <MessagesSquare className="size-5" />
          </span>
          <div>
            <h1 className="text-lg font-semibold">No sessions yet</h1>
            <p className="text-[13px] text-muted">
              A session groups the traces of one conversation. With the Python SDK registered, LangChain and LangGraph put your conversation ID on every
              trace.
            </p>
          </div>
        </div>
        <div className="overflow-hidden rounded-lg border">
          <Code text={SDK_INSTALL} prompt />
          <Code text={code} />
        </div>
        <AuthNote />
        <p className="mt-4 text-[12px] text-muted">
          <code className="font-mono">thread_id</code> and <code className="font-mono">conversation_id</code> work too.{" "}
          <DocsLink anchor="sessions">Another framework, or plain OpenTelemetry</DocsLink>: set the <code className="font-mono">session.id</code> attribute.
        </p>
      </div>
    </div>
  );
}
