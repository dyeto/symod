import { useInfiniteQuery } from "@tanstack/react-query";
import { createColumnHelper, flexRender, getCoreRowModel, useReactTable } from "@tanstack/react-table";
import { FlaskConical, Gauge, Loader2, Search, Sparkles, Wrench, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useSearchParams } from "react-router";
import { CostText, KindIcon, Kbd, StatusCell } from "@/components/bits";
import { EmptyState } from "@/components/EmptyState";
import { TopBar } from "@/components/Layout";
import { Button } from "@/components/ui/button";
import { Tooltip } from "@/components/ui/tooltip";
import { listTraces, type TraceSummary } from "@/lib/api";
import { useLiveInterval } from "@/lib/prefs";
import { conditionText, readCondition } from "@/lib/scores";
import { cn, formatAbsolute, formatDuration, formatRelative, formatTokens } from "@/lib/utils";

const col = createColumnHelper<TraceSummary>();

/**
 * hide: classes that hide a column when the table is narrow, so the name
 * keeps about 200px. Container queries on the table's box, not the screen:
 * the sidebar takes a varying share of it.
 */
type ColumnMeta = { className?: string; align?: string; hide?: string };

export function TracesPage() {
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const service = params.get("service") ?? "";
  const status = params.get("status") === "error" ? "error" : "";
  const tool = params.get("tool") ?? "";
  const toolFailed = tool !== "" && params.get("tool_failed") === "1";
  const score = readCondition(params);
  const scoreKey = score ? conditionText(score) : "";
  const experimentId = params.get("experiment_id") ?? "";
  const item = experimentId ? (params.get("item") ?? "") : "";
  const q = params.get("q") ?? "";
  const live = useLiveInterval();

  const query = useInfiniteQuery({
    queryKey: ["traces", service, status, tool, toolFailed, scoreKey, experimentId, item, q],
    queryFn: ({ pageParam }) => listTraces({ service, status, tool, toolFailed, score, experimentId, item, q, cursor: pageParam }),
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor || undefined,
    refetchInterval: live,
  });
  const traces = useMemo(() => query.data?.pages.flatMap((p) => p.traces) ?? [], [query.data]);

  // Highlight traces that arrive while the page is open.
  const seen = useRef<Set<string> | null>(null);
  const [fresh, setFresh] = useState<Set<string>>(new Set());
  useEffect(() => {
    if (!query.data) return;
    const ids = traces.map((t) => t.trace_id);
    if (seen.current) {
      const added = ids.filter((id) => !seen.current!.has(id));
      if (added.length) setFresh(new Set(added));
    }
    seen.current = new Set(ids);
  }, [traces, query.data]);
  useEffect(() => {
    seen.current = null; // filters changed: what is listed is not "new"
  }, [service, status, tool, toolFailed, scoreKey, experimentId, item, q]);

  // Re-render every 15s so relative times stay current.
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 15_000);
    return () => clearInterval(id);
  }, []);

  const columns = useMemo(
    () => [
      col.accessor("start_ns", {
        header: "Time",
        cell: (c) => (
          <Tooltip content={formatAbsolute(c.getValue())}>
            <span className="text-muted tabular">{formatRelative(c.getValue(), now)}</span>
          </Tooltip>
        ),
        meta: { className: "w-28" },
      }),
      col.accessor("name", {
        header: "Name",
        cell: (c) => (
          <div className="flex min-w-0 items-center gap-2">
            <KindIcon kind={c.row.original.root_kind} />
            <span className="truncate font-medium">{c.getValue()}</span>
          </div>
        ),
      }),
      ...(service
        ? []
        : [
            col.accessor("service", {
              header: "Project",
              cell: (c) => <span className="truncate text-muted">{c.getValue()}</span>,
              meta: { className: "w-36", hide: "hidden @4xl:table-cell" },
            }),
          ]),
      col.accessor("end_ns", {
        header: "Duration",
        cell: (c) => <span className="tabular">{formatDuration(c.getValue() - c.row.original.start_ns)}</span>,
        meta: { className: "w-24 text-right", align: "right", hide: "hidden @lg:table-cell" },
      }),
      col.display({
        id: "steps",
        header: "Steps",
        cell: (c) => {
          const t = c.row.original;
          return (
            <Tooltip content={`${t.span_count} spans: ${t.llm_count} LLM calls, ${t.tool_count} tool calls`}>
              <span className="inline-flex items-center gap-2.5 text-muted tabular">
                <span className="inline-flex items-center gap-1">
                  <Sparkles className="size-3 text-kind-llm" />
                  {t.llm_count}
                </span>
                <span className="inline-flex items-center gap-1">
                  <Wrench className="size-3 text-kind-tool" />
                  {t.tool_count}
                </span>
              </span>
            </Tooltip>
          );
        },
        meta: { className: "w-28", hide: "hidden @5xl:table-cell" },
      }),
      col.display({
        id: "tokens",
        header: "Tokens",
        cell: (c) => {
          const t = c.row.original;
          if (!t.tokens_in && !t.tokens_out) return <span className="text-muted">—</span>;
          return (
            <Tooltip content={`${t.tokens_in.toLocaleString()} in · ${t.tokens_out.toLocaleString()} out`}>
              <span className="tabular">
                {formatTokens(t.tokens_in)} <span className="text-muted">→</span> {formatTokens(t.tokens_out)}
              </span>
            </Tooltip>
          );
        },
        meta: { className: "w-28 text-right", align: "right", hide: "hidden @2xl:table-cell" },
      }),
      col.display({
        id: "cost",
        header: "Cost",
        cell: (c) => {
          const t = c.row.original;
          return <CostText cost={t.cost} unpriced={t.unpriced} hasTokens={t.tokens_in + t.tokens_out > 0} />;
        },
        meta: { className: "w-24 text-right", align: "right", hide: "hidden @xl:table-cell" },
      }),
      col.accessor("model", {
        header: "Model",
        cell: (c) => <span className="truncate font-mono text-[12px] text-muted">{c.getValue() || "—"}</span>,
        meta: { className: "w-44", hide: "hidden @7xl:table-cell" },
      }),
      col.accessor("status", {
        header: "Status",
        cell: (c) => <StatusCell status={c.getValue()} />,
        meta: { className: "w-20" },
      }),
    ],
    [service, now],
  );

  const table = useReactTable({ data: traces, columns, getCoreRowModel: getCoreRowModel(), getRowId: (t) => t.trace_id });

  // Keyboard: j/k to move, Enter to open.
  const [cursor, setCursor] = useState(-1);
  const rowsRef = useRef<HTMLTableSectionElement>(null);
  const open = (t: TraceSummary) => navigate(`/traces/${t.trace_id}${params.toString() ? `?${params}` : ""}`, { state: { from: `/traces?${params}` } });
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.target instanceof HTMLInputElement || e.metaKey || e.ctrlKey || e.altKey) return;
      if (e.key === "j" || e.key === "ArrowDown") setCursor((c) => Math.min(traces.length - 1, c + 1));
      else if (e.key === "k" || e.key === "ArrowUp") setCursor((c) => Math.max(0, c - 1));
      else if (e.key === "Enter" && traces[cursor]) open(traces[cursor]);
      else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });
  useEffect(() => {
    rowsRef.current?.querySelectorAll("tr")[cursor]?.scrollIntoView({ block: "nearest" });
  }, [cursor]);

  const setStatus = (s: string) => {
    const next = new URLSearchParams(params);
    if (s) next.set("status", s);
    else next.delete("status");
    setParams(next);
  };

  const clearTool = () => {
    const next = new URLSearchParams(params);
    next.delete("tool");
    next.delete("tool_failed");
    setParams(next);
  };

  const clearScore = () => {
    const next = new URLSearchParams(params);
    for (const k of ["score", "lt", "lte", "gt", "gte", "eq", "label"]) next.delete(k);
    setParams(next);
  };

  const clearExperiment = () => {
    const next = new URLSearchParams(params);
    next.delete("experiment_id");
    next.delete("item");
    setParams(next);
  };

  // The search box updates the URL once typing pauses.
  const [text, setText] = useState(q);
  useEffect(() => setText(q), [q]);
  useEffect(() => {
    if (text.trim() === q) return;
    const id = setTimeout(() => {
      const next = new URLSearchParams(params);
      if (text.trim()) next.set("q", text.trim());
      else next.delete("q");
      setParams(next, { replace: true });
    }, 300);
    return () => clearTimeout(id);
  }, [text, q, params, setParams]);

  const noTracesAtAll = query.isSuccess && traces.length === 0 && !service && !status && !tool && !score && !experimentId && !q;

  return (
    <>
      <TopBar>
        <h1 className="font-semibold">Traces</h1>
        <div className="ml-3 flex rounded-md border p-0.5" role="radiogroup" aria-label="Status filter">
          {[
            ["", "All"],
            ["error", "Errors"],
          ].map(([v, label]) => (
            <button
              key={v}
              role="radio"
              aria-checked={status === v}
              onClick={() => setStatus(v)}
              className={cn(
                "h-6 cursor-pointer rounded px-2.5 text-[12px] font-medium",
                status === v ? "bg-surface-2 text-foreground" : "text-muted hover:text-foreground",
              )}
            >
              {label}
            </button>
          ))}
        </div>
        <label className="ml-2 flex h-7 w-56 min-w-24 shrink items-center gap-1.5 rounded-md border bg-background px-2 focus-within:border-accent">
          <Search className="size-3.5 shrink-0 text-muted" />
          <input
            type="search"
            value={text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => e.key === "Escape" && setText("")}
            placeholder="Name, ID, session, model"
            aria-label="Search traces by name, ID, session or model"
            className="min-w-0 flex-1 bg-transparent text-[12px] outline-none"
          />
        </label>
        {tool && (
          <span className="ml-2 inline-flex h-6 min-w-0 items-center gap-1.5 rounded-md border bg-surface pr-0.5 pl-2 text-[12px]">
            <Wrench className="size-3 shrink-0 text-kind-tool" />
            <span className="truncate">
              {toolFailed ? "Failed" : "Called"} <span className="font-mono">{tool}</span>
            </span>
            <button onClick={clearTool} aria-label="Remove tool filter" className="flex size-5 cursor-pointer items-center justify-center rounded text-muted hover:text-foreground">
              <X className="size-3" />
            </button>
          </span>
        )}
        {score && (
          <span className="ml-2 inline-flex h-6 min-w-0 items-center gap-1.5 rounded-md border bg-surface pr-0.5 pl-2 text-[12px]">
            <Gauge className="size-3 shrink-0 text-muted" />
            <span className="truncate font-mono">{conditionText(score)}</span>
            <button onClick={clearScore} aria-label="Remove score filter" className="flex size-5 cursor-pointer items-center justify-center rounded text-muted hover:text-foreground">
              <X className="size-3" />
            </button>
          </span>
        )}
        {experimentId && (
          <span className="ml-2 inline-flex h-6 min-w-0 items-center gap-1.5 rounded-md border bg-surface pr-0.5 pl-2 text-[12px]">
            <FlaskConical className="size-3 shrink-0 text-muted" />
            <span className="truncate font-mono" title={experimentId}>
              {traces[0]?.experiment_name || experimentId}
              {item && <span className="text-muted"> · {item}</span>}
            </span>
            <button onClick={clearExperiment} aria-label="Remove experiment filter" className="flex size-5 cursor-pointer items-center justify-center rounded text-muted hover:text-foreground">
              <X className="size-3" />
            </button>
          </span>
        )}
        <span className="ml-auto hidden items-center gap-1 text-[12px] text-muted lg:inline-flex">
          <Kbd>j</Kbd>
          <Kbd>k</Kbd> to move, <Kbd>↵</Kbd> to open
        </span>
      </TopBar>

      {query.isPending ? (
        <div className="flex flex-1 items-center justify-center text-muted">
          <Loader2 className="size-5 animate-spin" />
        </div>
      ) : query.isError ? (
        <div className="flex flex-1 items-center justify-center text-[13px] text-danger">Could not load traces: {String(query.error.message)}</div>
      ) : noTracesAtAll ? (
        <EmptyState />
      ) : (
        <div className="@container flex-1 overflow-auto">
          <table className="w-full table-fixed border-collapse text-[13px]">
            <thead className="sticky top-0 z-10 bg-surface">
              {table.getHeaderGroups().map((hg) => (
                <tr key={hg.id} className="border-b">
                  {hg.headers.map((h) => {
                    const meta = h.column.columnDef.meta as ColumnMeta | undefined;
                    return (
                      <th
                        key={h.id}
                        className={cn("h-8 px-3 text-left text-[11px] font-semibold tracking-wide text-muted uppercase", meta?.className, meta?.hide)}
                      >
                        {flexRender(h.column.columnDef.header, h.getContext())}
                      </th>
                    );
                  })}
                </tr>
              ))}
            </thead>
            <tbody ref={rowsRef}>
              {table.getRowModel().rows.map((row, i) => (
                <tr
                  key={row.id}
                  onClick={() => open(row.original)}
                  onMouseEnter={() => setCursor(i)}
                  className={cn(
                    "h-9 cursor-pointer border-b border-border/60",
                    fresh.has(row.id) && "animate-new-row",
                    i === cursor ? "bg-surface-2" : "hover:bg-surface-2/60",
                    row.original.status === "error" && "shadow-[inset_2px_0_0_var(--danger)]",
                  )}
                >
                  {row.getVisibleCells().map((cell) => {
                    const meta = cell.column.columnDef.meta as ColumnMeta | undefined;
                    return (
                      <td key={cell.id} className={cn("truncate px-3", meta?.align === "right" && "text-right", meta?.hide)}>
                        {flexRender(cell.column.columnDef.cell, cell.getContext())}
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
          {traces.length === 0 && (
            <div className="p-10 text-center text-[13px] text-muted">{q ? `No trace name, ID, session or model contains “${q}”.` : "No traces match these filters."}</div>
          )}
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
