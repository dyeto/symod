import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertCircle, ArrowDown, ArrowDownRight, ArrowLeft, ArrowUp, ArrowLeftRight, ArrowUpRight, ChevronDown, ChevronRight, FlaskConical, Loader2 } from "lucide-react";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router";
import { CostText, StatusCell } from "@/components/bits";
import { Card, Empty, nameCell, tableCls, td, th, ViewToggle } from "@/components/dash";
import { AuthNote, Code, DocsLink } from "@/components/EmptyState";
import { sdkRegister, SDK_INSTALL } from "@/lib/sdk";
import { TopBar } from "@/components/Layout";
import { ScoreChips } from "@/components/ScoreChips";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Menu } from "@/components/ui/menu";
import { Select } from "@/components/ui/select";
import { Tooltip } from "@/components/ui/tooltip";
import {
  ApiError,
  compareExperiments,
  deleteExperiment,
  getExperiment,
  listExperimentNames,
  listExperiments,
  type ExperimentDetail,
  type ExperimentItem,
  type ExperimentSummary,
  type ItemScoreSummary,
  type Score,
  type ScoreDirection,
  type TraceSummary,
} from "@/lib/api";
import { useAuth, useRole } from "@/lib/auth";
import { better, experimentPath, experimentTraces, scoreNames, scoreNumber, summaryText } from "@/lib/experiments";
import { useLiveInterval } from "@/lib/prefs";
import { formatNumber, formatValue } from "@/lib/scores";
import { cn, formatAbsolute, formatCost, formatDuration, formatRelative } from "@/lib/utils";
import { DirectionSelect, Labels, Stat, TraceLink } from "./ScoresPage";

/** Re-renders every 15 s so relative times stay current. */
function useNow() {
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 15_000);
    return () => clearInterval(id);
  }, []);
  return now;
}

// ---------------------------------------------------------------- the list

const ALL_NAMES = "__all__";

export function ExperimentsPage() {
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const service = params.get("service") ?? "";
  const live = useLiveInterval(10_000);
  const { data: names } = useQuery({
    queryKey: ["experiment-names", service],
    queryFn: () => listExperimentNames(service || undefined),
    refetchInterval: live,
  });
  // A name that is not in this project (after a project change) is dropped.
  const urlName = params.get("name") ?? "";
  const name = urlName && names && !names.some((n) => n.name === urlName) ? "" : urlName;
  const setName = (v: string) => {
    const next = new URLSearchParams(params);
    if (v) next.set("name", v);
    else next.delete("name");
    setParams(next, { replace: true });
  };
  const query = useInfiniteQuery({
    queryKey: ["experiments", service, name],
    queryFn: ({ pageParam }) => listExperiments({ service, name, cursor: pageParam }),
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor || undefined,
    refetchInterval: live,
  });
  const exps = useMemo(() => query.data?.pages.flatMap((p) => p.experiments) ?? [], [query.data]);
  const now = useNow();

  // Two ticked runs are compared; a third tick replaces the first.
  const [selected, setSelected] = useState<string[]>([]);
  const toggle = (id: string) => setSelected((s) => (s.includes(id) ? s.filter((n) => n !== id) : [...s, id].slice(-2)));
  const compare = () => {
    // The older one is the baseline (A).
    const [a, b] = selected.map((id) => exps.find((e) => e.id === id)!).sort((x, y) => x.created_ns - y.created_ns);
    const q = new URLSearchParams({ a: a.id, b: b.id });
    if (service) q.set("service", service);
    navigate(`/experiments/compare?${q}`);
  };

  const itemCols = useMemo(() => {
    const names = new Set<string>();
    for (const e of exps) for (const s of e.item_scores) names.add(s.name);
    return [...names].sort();
  }, [exps]);
  const hasOwnScores = exps.some((e) => e.scores.length > 0);

  return (
    <>
      <TopBar>
        <h1 className="font-semibold">Experiments</h1>
        {names && names.length > 0 && (
          <Select
            ariaLabel="Experiment name"
            value={name || ALL_NAMES}
            onChange={(v) => setName(v === ALL_NAMES ? "" : v)}
            className="max-w-64"
            options={[
              { value: ALL_NAMES, label: "All experiments" },
              ...names.map((n) => ({ value: n.name, label: n.name, hint: n.runs.toLocaleString() })),
            ]}
          />
        )}
        <span className="hidden text-[12px] text-muted xl:inline">One row per run, most recent first</span>
        {exps.length > 0 && (
          <div className="ml-auto flex items-center gap-2">
            <span className="hidden text-[12px] text-muted md:inline">{selected.length < 2 ? "Tick two to compare" : null}</span>
            <Button variant={selected.length === 2 ? "primary" : "outline"} disabled={selected.length !== 2} onClick={compare}>
              Compare{selected.length > 0 && ` (${selected.length})`}
            </Button>
          </div>
        )}
      </TopBar>
      {query.isPending ? (
        <div className="flex flex-1 items-center justify-center text-muted">
          <Loader2 className="size-5 animate-spin" />
        </div>
      ) : query.isError ? (
        <div className="flex flex-1 items-center justify-center text-[13px] text-danger">Could not load experiments: {query.error.message}</div>
      ) : exps.length === 0 ? (
        service || name ? (
          <div className="p-10 text-center text-[13px] text-muted">{name ? "No runs of this experiment." : "No experiments in this project."}</div>
        ) : (
          <NoExperiments />
        )
      ) : (
        <div className="min-h-0 flex-1 overflow-auto">
          <table className="min-w-full border-collapse text-[13px] whitespace-nowrap">
            <thead className="sticky top-0 z-10 bg-surface">
              <tr className="border-b text-[11px] font-semibold tracking-wide text-muted uppercase">
                <th className="h-8 w-8 px-3" aria-label="Select" />
                <th className="h-8 px-3 text-left">Experiment</th>
                {!service && <th className="px-3 text-left">Project</th>}
                <th className="px-3 text-right">Items</th>
                <th className="px-3 text-left">Run</th>
                <th className="px-3 text-right">Duration</th>
                <th className="px-3 text-left">Errors</th>
                <th className="px-3 text-right">Cost</th>
                <th className="px-3 text-right">p95</th>
                {hasOwnScores && <th className="px-3 text-left">Experiment scores</th>}
                {itemCols.map((n) => (
                  <th key={n} className="px-3 text-right font-mono normal-case">
                    <Tooltip content="Item scores: the average, the share of true, or the most frequent label">
                      <span>{n}</span>
                    </Tooltip>
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {exps.map((e) => (
                <tr
                  key={e.id}
                  onClick={() => navigate(experimentPath(e.id, service))}
                  className={cn("h-9 cursor-pointer border-b border-border/60 hover:bg-surface-2/60", selected.includes(e.id) && "bg-accent-soft/40")}
                >
                  <td className="px-3" onClick={(ev) => ev.stopPropagation()}>
                    <input
                      type="checkbox"
                      aria-label={`Select ${e.name} (${formatAbsolute(e.created_ns)}) to compare`}
                      checked={selected.includes(e.id)}
                      onChange={() => toggle(e.id)}
                      className="size-3.5 cursor-pointer accent-[var(--accent)]"
                    />
                  </td>
                  <td className="max-w-80 truncate px-3 font-mono text-[12px]" title={e.name === e.id ? e.name : `${e.name} · run ${e.id}`}>
                    <span className="inline-flex min-w-0 items-center gap-2">
                      <FlaskConical className="size-3.5 shrink-0 text-muted" />
                      <span className="truncate">{e.name}</span>
                    </span>
                  </td>
                  {!service && <td className="max-w-40 truncate px-3 text-muted">{e.service}</td>}
                  <td className="px-3 text-right tabular">{e.items.toLocaleString()}</td>
                  <td className="px-3">
                    <Tooltip content={formatAbsolute(e.created_ns)}>
                      <span className="text-muted tabular">{formatRelative(e.created_ns, now)}</span>
                    </Tooltip>
                  </td>
                  <td className="px-3 text-right tabular">{e.traces > 0 ? formatDuration(e.end_ns - e.first_ns) : <span className="text-muted">—</span>}</td>
                  <td className="px-3">
                    <Errors n={e.errors} />
                  </td>
                  <td className="px-3 text-right">
                    <CostText cost={e.cost} unpriced={e.unpriced} hasTokens={e.tokens_in + e.tokens_out > 0} />
                  </td>
                  <td className="px-3 text-right tabular">{formatDuration(e.p95_ns)}</td>
                  {hasOwnScores && (
                    <td className="px-3" onClick={(ev) => ev.stopPropagation()}>
                      <ScoreChips scores={e.scores} link={false} className="flex-nowrap" />
                    </td>
                  )}
                  {itemCols.map((n) => {
                    const s = e.item_scores.find((x) => x.name === n);
                    return (
                      <td key={n} className="px-3 text-right tabular">
                        {s ? <span title={`${s.count} scored items`}>{summaryText(s)}</span> : <span className="text-muted">—</span>}
                      </td>
                    );
                  })}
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

function Errors({ n }: { n: number }) {
  if (n === 0) return <span className="text-muted">—</span>;
  return (
    <span className="inline-flex items-center gap-1 font-medium text-danger tabular">
      <AlertCircle className="size-3.5" />
      {n}
    </span>
  );
}

function NoExperiments() {
  const origin = window.location.origin;
  const authOn = !!useAuth().data?.enabled;
  const code = `${sdkRegister(origin, authOn)}

# Keep item IDs the same from one experiment to the next.
dataset = [{"id": "q1", "input": "...", "expected": "..."}, ...]

def correct(output, expected):  # a scorer: its name is the score's
    return output == expected

symod.run_experiment(
    "prompt-v2",  # run it again: a new run under the same name
    data=dataset,
    task=lambda item: agent.invoke(item["input"]),
    scorers=[correct],
)`;
  return (
    <div className="flex flex-1 items-start justify-center overflow-auto p-8">
      <div className="w-full max-w-2xl pt-6">
        <div className="mb-5 flex items-center gap-3">
          <span className="flex size-10 items-center justify-center rounded-xl bg-accent-soft text-accent">
            <FlaskConical className="size-5" />
          </span>
          <div>
            <h1 className="text-lg font-semibold">No experiments yet</h1>
            <p className="text-[13px] text-muted">
              An experiment is one pass of your dataset through your agent. The Python SDK runs the items, traces each one and sends your scores.
            </p>
          </div>
        </div>
        <div className="overflow-hidden rounded-lg border">
          <Code text={SDK_INSTALL} prompt />
          <Code text={code} />
        </div>
        <AuthNote />
        <ul className="mt-4 flex list-disc flex-col gap-1.5 pl-5 text-[13px] text-muted">
          <li>The comparison matches items by ID: tick two experiments in the list to compare them.</li>
          <li>
            A score for the whole experiment (an F1, a pass rate) comes from <code className="font-mono text-foreground">experiment_scorers</code>, which get every
            item's result.
          </li>
          <li>Each call is a new run: pick the name above the list and tick two runs to see what changed.</li>
        </ul>
        <p className="mt-3 text-[12px] text-muted">
          <DocsLink anchor="experiments">Another language</DocsLink>: tag each item's root span with <code className="font-mono">symod.experiment.id</code> (one per
          run), <code className="font-mono">symod.experiment.name</code> and <code className="font-mono">symod.experiment.item.id</code>.
        </p>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- one experiment

function Back({ service }: { service: string | null }) {
  return (
    <>
      <Link to={`/experiments${service ? `?service=${encodeURIComponent(service)}` : ""}`} className="inline-flex shrink-0 items-center gap-1.5 text-muted hover:text-foreground">
        <ArrowLeft className="size-3.5" />
        <span className="hidden md:inline">Experiments</span>
      </Link>
      <ChevronRight className="hidden size-3.5 shrink-0 text-muted/60 md:block" />
    </>
  );
}

const notFound = (err: unknown) => err instanceof ApiError && err.status === 404;

export function ExperimentPage() {
  const id = useParams()["*"] ?? "";
  const [params] = useSearchParams();
  const service = params.get("service");
  const canDelete = useRole() !== "viewer";
  // The items are sorted, searched and paged on the server.
  const { sort, by } = useSort("item");
  const [q, setQ] = useState("");
  const [limit, setLimit] = useState(ITEM_PAGE);
  useEffect(() => setLimit(ITEM_PAGE), [sort, q, id]);
  const { data, error, isFetching } = useQuery({
    queryKey: ["experiment", id, sort.key, sort.dir, q, limit],
    queryFn: () => getExperiment(id, { sort: sort.key, desc: sort.dir === "desc", limit, q }),
    refetchInterval: useLiveInterval(10_000),
    placeholderData: keepPreviousData,
    retry: (n, err) => !notFound(err) && n < 2,
  });
  const e = data?.experiment.id === id ? data.experiment : undefined;
  return (
    <>
      <TopBar>
        <Back service={service} />
        <span className="min-w-16 truncate font-mono font-semibold" title={e && e.name !== id ? `${e.name} · run ${id}` : id}>
          {e?.name ?? id}
        </span>
        {e && <span className="hidden shrink-0 text-[12px] text-muted md:inline">{formatAbsolute(e.created_ns)}</span>}
        <span className="ml-auto flex shrink-0 items-center gap-3 text-[12px]">
          {data && e && data.other_runs.length > 0 && <OtherRuns e={e} runs={data.other_runs} service={service} />}
          <TraceLink to={experimentTraces(id)}>All traces</TraceLink>
          {canDelete && e && <DeleteRun e={e} service={service} />}
        </span>
      </TopBar>
      <div className="min-h-0 flex-1 overflow-auto">
        {error ? (
          <div className="p-6 text-[13px] text-muted">{notFound(error) ? "No experiment with this ID." : `Could not load the experiment: ${error.message}`}</div>
        ) : !data ? (
          <div className="p-6 text-[13px] text-muted">Loading…</div>
        ) : (
          <div className="mx-auto flex max-w-[1600px] flex-col gap-4 p-4">
            <Totals e={data.experiment} />
            {data.experiment.scores.length > 0 && (
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-[11px] font-semibold tracking-wide text-muted uppercase">Experiment scores</span>
                <ScoreChips scores={data.experiment.scores} link={false} />
              </div>
            )}
            {data.experiment.item_scores.length > 0 && <ItemScores scores={data.experiment.item_scores} />}
            <ItemsCard
              d={data}
              id={id}
              sort={sort}
              by={by}
              q={q}
              onQuery={setQ}
              loading={isFetching}
              onMore={() => setLimit((n) => n + ITEM_PAGE)}
            />
            {data.unassigned_count > 0 && <Unassigned traces={data.unassigned} count={data.unassigned_count} id={id} />}
          </div>
        )}
      </div>
    </>
  );
}

/** The other runs of the same name: one click compares with this run, the older as A. */
function OtherRuns({ e, runs, service }: { e: ExperimentSummary; runs: { id: string; created_ns: number }[]; service: string | null }) {
  const navigate = useNavigate();
  const compareWith = (r: { id: string; created_ns: number }) => {
    const [a, b] = r.created_ns <= e.created_ns ? [r.id, e.id] : [e.id, r.id];
    const q = new URLSearchParams({ a, b });
    if (service) q.set("service", service);
    navigate(`/experiments/compare?${q}`);
  };
  return (
    <Menu
      ariaLabel="Compare with another run"
      trigger={
        <button className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-md border px-2 text-muted hover:bg-surface-2 hover:text-foreground">
          Other runs
          <span className="tabular">{runs.length}</span>
          <ChevronDown className="size-3.5" />
        </button>
      }
      items={runs.map((r) => ({ label: `Compare with ${formatAbsolute(r.created_ns)}`, onSelect: () => compareWith(r) }))}
    />
  );
}

/** Deletes the run with its traces and scores, after a confirmation. */
function DeleteRun({ e, service }: { e: ExperimentSummary; service: string | null }) {
  const [open, setOpen] = useState(false);
  const qc = useQueryClient();
  const navigate = useNavigate();
  const m = useMutation({
    mutationFn: () => deleteExperiment(e.id),
    onSuccess: () => {
      qc.removeQueries({ queryKey: ["experiment", e.id] });
      qc.invalidateQueries({ queryKey: ["experiments"] });
      qc.invalidateQueries({ queryKey: ["experiment-names"] });
      navigate(`/experiments${service ? `?service=${encodeURIComponent(service)}` : ""}`);
    },
  });
  return (
    <>
      <button onClick={() => setOpen(true)} className="inline-flex h-7 cursor-pointer items-center rounded-md border px-2 text-danger hover:bg-danger-soft">
        Delete
      </button>
      <Dialog
        open={open}
        onOpenChange={setOpen}
        title={`Delete the run of ${e.name}?`}
        description={`Its ${e.traces.toLocaleString()} ${e.traces === 1 ? "trace" : "traces"} and all their scores are deleted, with the experiment's own scores. This cannot be undone.`}
      >
        {m.isError && <p className="mt-2 text-[13px] text-danger">{m.error.message}</p>}
        <div className="mt-4 flex justify-end gap-2">
          <Button size="md" onClick={() => setOpen(false)}>
            Cancel
          </Button>
          <Button size="md" className="border-danger/40 text-danger hover:bg-danger-soft" onClick={() => m.mutate()} disabled={m.isPending}>
            {m.isPending && <Loader2 className="animate-spin" />}
            Delete
          </Button>
        </div>
      </Dialog>
    </>
  );
}

/** A metadata value as text: strings as they are, the rest as JSON. */
const metaText = (v: unknown) => (typeof v === "string" ? v : JSON.stringify(v));

function Totals({ e }: { e: ExperimentSummary }) {
  const now = useNow();
  const retries = e.traces - e.items;
  return (
    <div className="flex flex-wrap items-center gap-x-6 gap-y-2 rounded-lg border bg-background px-4 py-3 text-[13px]">
      <Stat label="Project">{e.service}</Stat>
      <Stat label="Items">{e.items.toLocaleString()}</Stat>
      {retries > 0 && (
        <Tooltip content="Traces beyond one per item: retries, or traces without an item ID. They count in cost and errors.">
          <span>
            <Stat label="Traces">{e.traces.toLocaleString()}</Stat>
          </span>
        </Tooltip>
      )}
      <Stat label="Errors">{e.errors ? <span className="text-danger">{e.errors}</span> : "0"}</Stat>
      <Stat label="Cost">
        <CostText cost={e.cost} unpriced={e.unpriced} hasTokens={e.tokens_in + e.tokens_out > 0} />
      </Stat>
      <Stat label="p50">{formatDuration(e.p50_ns)}</Stat>
      <Stat label="p95">{formatDuration(e.p95_ns)}</Stat>
      {e.traces > 0 && (
        <Tooltip content={`${formatAbsolute(e.first_ns)} → ${formatAbsolute(e.end_ns)}`}>
          <span>
            <Stat label="Started">
              {formatRelative(e.first_ns, now)} <span className="font-normal text-muted">· took {formatDuration(e.end_ns - e.first_ns)}</span>
            </Stat>
          </span>
        </Tooltip>
      )}
      {e.metadata && Object.keys(e.metadata).length > 0 && (
        <Tooltip content={<pre className="max-w-md font-mono text-[11px] whitespace-pre-wrap">{JSON.stringify(e.metadata, null, 2)}</pre>}>
          <span className="min-w-0 flex-1 basis-64 truncate font-mono text-[12px]">
            {Object.entries(e.metadata).map(([k, v], i) => (
              <span key={k}>
                {i > 0 && <span className="text-muted"> · </span>}
                <span className="text-muted">{k}:</span> {metaText(v)}
              </span>
            ))}
          </span>
        </Tooltip>
      )}
    </div>
  );
}

function ItemScores({ scores }: { scores: ItemScoreSummary[] }) {
  return (
    <Card title="Item scores" right={<span className="text-[12px] text-muted">On the latest trace of each item</span>}>
      <table className={tableCls}>
        <thead className="text-muted">
          <tr>
            <th className={cn(th, "text-left")}>Name</th>
            <th className={cn(th, "text-right")}>Items</th>
            <th className={cn(th, "text-right")}>Value</th>
            <th className={cn(th, "hidden text-left lg:table-cell")}>Labels</th>
            <th className={cn(th, "hidden text-left md:table-cell")}>Better</th>
          </tr>
        </thead>
        <tbody className="tabular">
          {scores.map((s) => (
            <tr key={s.name} className="border-t">
              <td className={cn(td, nameCell, "font-mono")}>{s.name}</td>
              <td className={cn(td, "text-right")}>{s.count.toLocaleString()}</td>
              <td className={cn(td, "text-right")}>{s.avg === null ? "—" : s.is_bool ? `${Math.round(s.avg * 100)}% true` : `avg ${formatNumber(s.avg)}`}</td>
              <td className={cn(td, "hidden max-w-72 truncate lg:table-cell")}>
                <Labels summary={s} />
              </td>
              <td className={cn(td, "hidden md:table-cell")}>
                <DirectionSelect name={s.name} value={s.direction} disabled={s.values === 0} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </Card>
  );
}

// ---------------------------------------------------------------- sorting

type SortDir = "asc" | "desc";

function useSort(initial: string) {
  const [sort, setSort] = useState<{ key: string; dir: SortDir }>({ key: initial, dir: "asc" });
  const by = (key: string) => setSort((s) => (s.key === key ? { key, dir: s.dir === "asc" ? "desc" : "asc" } : { key, dir: key === initial ? "asc" : "desc" }));
  return { sort, by };
}

function SortTh({ k, sort, by, className, children }: { k: string; sort: { key: string; dir: SortDir }; by: (k: string) => void; className?: string; children: ReactNode }) {
  const active = sort.key === k;
  const Icon = sort.dir === "asc" ? ArrowUp : ArrowDown;
  return (
    <th className={cn(th, className)} aria-sort={active ? (sort.dir === "asc" ? "ascending" : "descending") : undefined}>
      <button onClick={() => by(k)} className={cn("inline-flex cursor-pointer items-center gap-1 hover:text-foreground", active && "text-foreground")}>
        {children}
        {active && <Icon className="size-3" />}
      </button>
    </th>
  );
}

// ---------------------------------------------------------------- items

const textCell = "max-w-64 truncate text-muted";

/** A score in a cell: its value and label, the explanation on hover. */
function ScoreCell({ s }: { s?: Score }) {
  if (!s) return <span className="text-muted">—</span>;
  const text = (
    <span>
      {s.value !== undefined && formatValue(s.value)}
      {s.value !== undefined && s.label && " "}
      {s.label}
    </span>
  );
  return s.explanation ? <Tooltip content={<span className="whitespace-pre-wrap">{s.explanation}</span>}>{text}</Tooltip> : text;
}

const ITEM_PAGE = 50;

function ItemsCard({
  d,
  id,
  sort,
  by,
  q,
  onQuery,
  loading,
  onMore,
}: {
  d: ExperimentDetail;
  id: string;
  sort: { key: string; dir: SortDir };
  by: (k: string) => void;
  q: string;
  onQuery: (q: string) => void;
  loading: boolean;
  onMore: () => void;
}) {
  const navigate = useNavigate();
  const items = d.items;
  const total = d.experiment.items;
  // Every item score's name, not only those on this page.
  const names = useMemo(() => [...new Set(d.experiment.item_scores.map((s) => s.name))].sort(), [d.experiment.item_scores]);

  // The search box updates the query once typing pauses.
  const [text, setText] = useState(q);
  useEffect(() => {
    if (text.trim() === q) return;
    const id = setTimeout(() => onQuery(text.trim()), 300);
    return () => clearTimeout(id);
  }, [text, q, onQuery]);

  return (
    <Card
      title={`Items ${total.toLocaleString()}`}
      right={
        <>
          {loading && <Loader2 className="size-3.5 animate-spin text-muted" />}
          {total > 0 && (
            <span className="hidden text-[12px] text-muted sm:inline">
              {items.length.toLocaleString()} of {d.matched.toLocaleString()}
              {q && ` matching “${q}”`}
            </span>
          )}
          {total > 0 && (
            <input
              type="search"
              value={text}
              onChange={(e) => setText(e.target.value)}
              placeholder="Find an item ID"
              aria-label="Find an item ID"
              className="h-7 w-40 rounded-md border bg-background px-2 text-[12px] outline-none focus:border-accent"
            />
          )}
        </>
      }
    >
      {total === 0 ? (
        <Empty>No trace of this experiment has an item ID (symod.experiment.item.id).</Empty>
      ) : items.length === 0 ? (
        <Empty>No item ID contains “{q}”.</Empty>
      ) : (
        <table className={tableCls}>
          <thead className="text-muted">
            <tr>
              <SortTh k="item" sort={sort} by={by} className="text-left">
                Item
              </SortTh>
              <th className={cn(th, "text-left")}>Input</th>
              <th className={cn(th, "hidden text-left lg:table-cell")}>Output</th>
              {names.map((n) => (
                <SortTh key={n} k={`score:${n}`} sort={sort} by={by} className="text-right font-mono">
                  {n}
                </SortTh>
              ))}
              <SortTh k="duration" sort={sort} by={by} className="text-right">
                Duration
              </SortTh>
              <SortTh k="cost" sort={sort} by={by} className="text-right">
                Cost
              </SortTh>
              <SortTh k="status" sort={sort} by={by} className="text-left">
                Status
              </SortTh>
            </tr>
          </thead>
          <tbody className="tabular">
            {items.map((it) => (
              <tr key={it.item} className="cursor-pointer border-t hover:bg-surface" onClick={() => navigate(`/traces/${it.trace.trace_id}`)}>
                <td className={cn(td, "max-w-48 truncate font-mono")} title={it.item}>
                  {it.item}
                  {it.runs > 1 && (
                    <Link
                      to={experimentTraces(id, it.item)}
                      onClick={(e) => e.stopPropagation()}
                      className="ml-1.5 rounded bg-surface-2 px-1 text-[11px] text-muted hover:text-foreground"
                      title={`${it.runs} runs; the latest counts. Click for all.`}
                    >
                      ×{it.runs}
                    </Link>
                  )}
                </td>
                <td className={cn(td, textCell)} title={it.input}>
                  {it.input || "—"}
                </td>
                <td className={cn(td, textCell, "hidden lg:table-cell")} title={it.output}>
                  {it.output || "—"}
                </td>
                {names.map((n) => (
                  <td key={n} className={cn(td, "text-right")}>
                    <ScoreCell s={it.scores.find((s) => s.name === n)} />
                  </td>
                ))}
                <td className={cn(td, "text-right")}>{formatDuration(it.trace.end_ns - it.trace.start_ns)}</td>
                <td className={cn(td, "text-right")}>
                  <CostText cost={it.trace.cost} unpriced={it.trace.unpriced} hasTokens={it.trace.tokens_in + it.trace.tokens_out > 0} />
                </td>
                <td className={td}>
                  <StatusCell status={it.trace.status} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {items.length < d.matched && (
        <div className="flex justify-center border-t p-2">
          <Button onClick={onMore} disabled={loading}>
            Show {Math.min(ITEM_PAGE, d.matched - items.length)} more
          </Button>
        </div>
      )}
    </Card>
  );
}

function Unassigned({ traces, count, id }: { traces: TraceSummary[]; count: number; id: string }) {
  const navigate = useNavigate();
  const now = useNow();
  return (
    <Card
      title={`Traces without an item ${count}`}
      right={<span className="text-[12px] text-muted">Not in the items above: they have no symod.experiment.item.id</span>}
    >
      <table className={tableCls}>
        <tbody className="tabular">
          {traces.map((t) => (
            <tr key={t.trace_id} className="cursor-pointer border-t first:border-t-0 hover:bg-surface" onClick={() => navigate(`/traces/${t.trace_id}`)}>
              <td className={cn(td, "w-28 text-muted")}>{formatRelative(t.start_ns, now)}</td>
              <td className={cn(td, nameCell)}>{t.name}</td>
              <td className={cn(td, "text-right")}>{formatDuration(t.end_ns - t.start_ns)}</td>
              <td className={td}>
                <StatusCell status={t.status} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {count > traces.length && (
        <div className="border-t px-3 py-2 text-[12px]">
          <TraceLink to={experimentTraces(id)}>All {count} in the trace list</TraceLink>
        </div>
      )}
    </Card>
  );
}

// ---------------------------------------------------------------- compare

/**
 * A change from a to b: an arrow and the difference, green when better and
 * red when worse by the direction, grey without one. The arrow means the
 * color is never the only sign.
 */
function Delta({ a, b, direction, format }: { a?: number; b?: number; direction: ScoreDirection; format: (d: number) => string }) {
  if (a === undefined || b === undefined) return <span className="text-muted">—</span>;
  const diff = b - a;
  if (Math.abs(diff) < 1e-12) return <span className="text-muted">=</span>;
  const good = better(a, b, direction);
  const Icon = diff > 0 ? ArrowUpRight : ArrowDownRight;
  return (
    <span className={cn("inline-flex shrink-0 items-center whitespace-nowrap", good === null ? "text-muted" : good ? "text-good" : "text-danger")}>
      <Icon className="size-3.5" />
      {diff > 0 ? "+" : "−"}
      {format(Math.abs(diff))}
    </span>
  );
}

const sig = new Intl.NumberFormat(undefined, { maximumSignificantDigits: 2 });
const pts = (d: number) => `${Math.round(d * 100)} pts`;

type MetricGroup = "experiment" | "item" | "run";

const GROUPS: { id: MetricGroup; title: string }[] = [
  { id: "experiment", title: "Experiment scores" },
  { id: "item", title: "Item scores" },
  { id: "run", title: "Runs" },
];

interface MetricRow {
  group: MetricGroup;
  label: ReactNode;
  a?: number;
  b?: number;
  show: (v: number) => string;
  diff: (d: number) => string;
  direction: ScoreDirection;
  /** The bars' full length: 1 for shares; the larger value otherwise. */
  max?: number;
  /** Label-only scores: their distributions, shown instead of a and b, with no change. */
  labels?: [ItemScoreSummary | undefined, ItemScoreSummary | undefined];
}

type Comparison = Awaited<ReturnType<typeof compareExperiments>>;

/** Each score's direction, from the summaries and the counts. */
function directionsOf(c: Comparison) {
  const directions = new Map<string, ScoreDirection>();
  for (const s of [...c.a.item_scores, ...c.b.item_scores]) directions.set(s.name, s.direction);
  for (const ch of c.changes) directions.set(ch.name, ch.direction);
  return (n: string) => directions.get(n) ?? "higher";
}

/** The rows of the overview: run totals, experiment scores, item score averages. */
function metricRows(c: Comparison): MetricRow[] {
  const dir = directionsOf(c);
  const count = (v: number) => v.toLocaleString();
  const rows: MetricRow[] = [
    {
      group: "run",
      label: "Items",
      a: c.a.items,
      b: c.b.items,
      show: count,
      diff: count,
      direction: "none",
    },
    {
      group: "run",
      label: "Errors",
      a: c.a.errors,
      b: c.b.errors,
      show: count,
      diff: count,
      direction: "lower",
    },
    {
      group: "run",
      label: "Cost",
      a: c.a.cost,
      b: c.b.cost,
      show: formatCost,
      diff: formatCost,
      direction: "lower",
    },
    {
      group: "run",
      label: "Latency p50",
      a: c.a.p50_ns,
      b: c.b.p50_ns,
      show: formatDuration,
      diff: formatDuration,
      direction: "lower",
    },
    {
      group: "run",
      label: "Latency p95",
      a: c.a.p95_ns,
      b: c.b.p95_ns,
      show: formatDuration,
      diff: formatDuration,
      direction: "lower",
    },
  ];
  for (const n of scoreNames([c.a.scores, c.b.scores])) {
    const sa = c.a.scores.find((s) => s.name === n);
    const sb = c.b.scores.find((s) => s.name === n);
    const bool = typeof (sa ?? sb)?.value === "boolean";
    rows.push({
      group: "experiment",
      label: <ScoreLabel name={n} />,
      a: scoreNumber(sa),
      b: scoreNumber(sb),
      show: (v) => (bool ? formatValue(v === 1) : formatNumber(v)),
      diff: bool ? () => "changed" : (d) => sig.format(d),
      direction: dir(n),
      max: bool ? 1 : undefined,
    });
  }
  const itemNames = [...new Set([...c.a.item_scores, ...c.b.item_scores].map((s) => s.name))].sort();
  for (const n of itemNames) {
    const sa = c.a.item_scores.find((s) => s.name === n);
    const sb = c.b.item_scores.find((s) => s.name === n);
    const bool = (sa ?? sb)!.is_bool;
    if ((sa?.values ?? 0) === 0 && (sb?.values ?? 0) === 0) {
      rows.push({
        group: "item",
        label: <ScoreLabel name={n} kind="labels" />,
        show: String,
        diff: String,
        direction: "none",
        labels: [sa, sb],
      });
      continue;
    }
    rows.push({
      group: "item",
      label: <ScoreLabel name={n} kind={bool ? "share of true" : "average"} />,
      a: sa?.avg ?? undefined,
      b: sb?.avg ?? undefined,
      show: (v) => (bool ? `${Math.round(v * 100)}%` : formatNumber(v)),
      diff: bool ? pts : (d) => sig.format(d),
      direction: dir(n),
      max: bool ? 1 : undefined,
    });
  }
  return rows;
}

function ScoreLabel({ name, kind }: { name: string; kind?: string }) {
  return (
    <span>
      <span className="font-mono">{name}</span>
      {kind && <span className="text-muted"> {kind}</span>}
    </span>
  );
}

/** The groups that have rows, in order: experiment scores, item scores, runs. */
function grouped(rows: MetricRow[]) {
  return GROUPS.map((g) => ({
    ...g,
    rows: rows.filter((r) => r.group === g.id),
  })).filter((g) => g.rows.length > 0);
}

type Tab = "overview" | "items";

export function ComparePage() {
  const [params, setParams] = useSearchParams();
  const a = params.get("a") ?? "";
  const b = params.get("b") ?? "";
  const service = params.get("service");
  const tab: Tab = params.get("tab") === "items" ? "items" : "overview";
  const sort = params.get("sort") ?? "worse";
  const reverse = params.get("reverse") === "1";
  const q = params.get("q") ?? "";
  const setParam = (changes: Record<string, string | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "") next.delete(k);
      else next.set(k, v);
    }
    setParams(next, { replace: true });
  };

  // "Show more" grows the page; a new order or search starts again at 25.
  const [limit, setLimit] = useState(PAGE);
  const [onlyLimit, setOnlyLimit] = useState(PAGE);
  useEffect(() => setLimit(PAGE), [sort, reverse, q]);

  const { data, error, isFetching } = useQuery({
    queryKey: ["experiment", "compare", a, b, sort, reverse, q, limit, onlyLimit],
    queryFn: () => compareExperiments(a, b, { sort, reverse, q, limit, onlyLimit }),
    enabled: !!a && !!b,
    refetchInterval: useLiveInterval(10_000),
    placeholderData: keepPreviousData,
    retry: (n, err) => !notFound(err) && n < 2,
  });
  return (
    <>
      <TopBar>
        <Back service={service} />
        <span className="shrink-0 font-semibold">Compare</span>
      </TopBar>
      <div className="min-h-0 flex-1 overflow-auto">
        {!a || !b ? (
          <div className="p-6 text-[13px] text-muted">Tick two experiments in the list to compare them.</div>
        ) : error ? (
          <div className="p-6 text-[13px] text-muted">{notFound(error) ? "One of these experiments no longer exists." : `Could not compare: ${error.message}`}</div>
        ) : !data ? (
          <div className="p-6 text-[13px] text-muted">Loading…</div>
        ) : (
          <div className="mx-auto flex max-w-[1600px] flex-col gap-4 p-4">
            <Heading c={data} onSwap={() => setParam({ a: b, b: a })} />
            <Tabs tab={tab} onChange={(t) => setParam({ tab: t === "overview" ? null : t })} />
            {tab === "overview" ? (
              <Overview
                c={data}
                onItems={(s) =>
                  setParam({
                    tab: "items",
                    sort: s === "worse" ? null : s,
                    reverse: null,
                  })
                }
              />
            ) : (
              <Items
                c={data}
                sort={sort}
                reverse={reverse}
                q={q}
                loading={isFetching}
                onSort={(s, r) =>
                  setParam({
                    sort: s === "worse" ? null : s,
                    reverse: r ? "1" : null,
                  })
                }
                onQuery={(v) => setParam({ q: v })}
                onMore={() => setLimit((n) => n + PAGE)}
                onMoreOnly={() => setOnlyLimit((n) => n + PAGE)}
              />
            )}
          </div>
        )}
      </div>
    </>
  );
}

const PAGE = 25;

const TABS: { id: Tab; label: string }[] = [
  { id: "overview", label: "Overview" },
  { id: "items", label: "Items" },
];

/** Real tabs, under the heading: a row with an underline on the active one. */
function Tabs({ tab, onChange }: { tab: Tab; onChange: (t: Tab) => void }) {
  return (
    <div className="-mb-1 flex gap-6 border-b" role="tablist" aria-label="View">
      {TABS.map((t) => (
        <button
          key={t.id}
          role="tab"
          aria-selected={tab === t.id}
          onClick={() => onChange(t.id)}
          className={cn(
            "-mb-px cursor-pointer border-b-2 px-1 pb-2 text-[14px] font-medium",
            tab === t.id ? "border-accent text-foreground" : "border-transparent text-muted hover:border-border hover:text-foreground",
          )}
        >
          {t.label}
        </button>
      ))}
    </div>
  );
}

/** A and B, always visible: what is compared. */
function Heading({ c, onSwap }: { c: Comparison; onSwap: () => void }) {
  const side = (tag: string, e: ExperimentSummary, color: string) => (
    <span className="inline-flex min-w-0 items-center gap-2">
      <span className="size-2.5 shrink-0 rounded-sm" style={{ background: color }} aria-hidden />
      <ExperimentName tag={tag} e={e} />
      <span className="shrink-0 text-[12px] text-muted">
        {formatAbsolute(e.created_ns)} · {e.items.toLocaleString()} items
      </span>
    </span>
  );
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2 rounded-lg border bg-background px-4 py-3 text-[13px]">
      {side("A", c.a, "var(--cat-1)")}
      <Tooltip content="Swap A and B: B is always compared to A">
        <button
          onClick={onSwap}
          aria-label="Swap A and B"
          className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 rounded-md border px-2 text-[12px] text-muted hover:bg-surface-2 hover:text-foreground"
        >
          <ArrowLeftRight className="size-3.5" />
          Swap
        </button>
      </Tooltip>
      {side("B", c.b, "var(--cat-2)")}
      <span className="ml-auto text-[12px] text-muted">
        {c.both.toLocaleString()} items in both
        {c.only_a_count + c.only_b_count > 0 && ` · ${c.only_a_count.toLocaleString()} only in A · ${c.only_b_count.toLocaleString()} only in B`}
      </span>
    </div>
  );
}

// ---------------------------------------------------------------- compare: overview

/** A or B with its color, inline in a sentence. */
function Side({ tag, color }: { tag: string; color: string }) {
  return (
    <span className="inline-flex items-center gap-1 font-medium text-foreground">
      <span className="size-2 rounded-sm" style={{ background: color }} aria-hidden />
      {tag}
    </span>
  );
}

function Overview({ c, onItems }: { c: Comparison; onItems: (sort: string) => void }) {
  const [changeView, setChangeView] = useState<"chart" | "table">("chart");
  const rows = metricRows(c);
  return (
    <>
      <Card
        title={
          <span className="inline-flex min-w-0 flex-wrap items-center gap-x-1.5">
            Item by item
            <span className="font-normal text-muted">
              · <Side tag="B" color="var(--cat-2)" /> compared to <Side tag="A" color="var(--cat-1)" />
            </span>
          </span>
        }
        right={
          <>
            <span className="hidden text-[12px] text-muted md:inline">Items in both, by each score's direction</span>
            <ViewToggle value={changeView} onChange={setChangeView} />
          </>
        }
      >
        {c.changes.length === 0 ? (
          <Empty>No score has a value on the same item in both.</Empty>
        ) : changeView === "chart" ? (
          <ChangeBars changes={c.changes} onItems={onItems} />
        ) : (
          <ChangeTable changes={c.changes} />
        )}
      </Card>
      {grouped(rows).map((g) => (
        <MetricCard key={g.id} c={c} title={g.title} rows={g.rows} />
      ))}
    </>
  );
}

/**
 * One bar per score: items worse (left, red), the same (grey), better
 * (right, green), with the counts written so the color is not the only sign.
 */
function ChangeBars({ changes, onItems }: { changes: Comparison["changes"]; onItems: (sort: string) => void }) {
  return (
    <div className="flex flex-col gap-2 p-3">
      {changes.map((ch) => {
        const none = ch.direction === "none";
        const parts = none
          ? [
              { n: ch.changed, color: "var(--cat-7)", label: "changed" },
              { n: ch.same, color: "var(--series-neutral)", label: "same" },
            ]
          : [
              { n: ch.worse, color: "var(--danger)", label: "worse" },
              { n: ch.same, color: "var(--series-neutral)", label: "same" },
              { n: ch.better, color: "var(--good)", label: "better" },
            ];
        const total = parts.reduce((s, p) => s + p.n, 0);
        return (
          <div key={ch.name} className="grid grid-cols-[minmax(6rem,12rem)_1fr] items-center gap-3 text-[12px] md:grid-cols-[minmax(6rem,12rem)_1fr_16rem]">
            <button
              onClick={() => onItems(`score:${ch.name}`)}
              className="cursor-pointer truncate text-left font-mono hover:underline"
              title={`See the items ranked by ${ch.name}`}
            >
              {ch.name}
            </button>
            <div className="flex h-4 gap-[2px] overflow-hidden rounded-[3px]" role="img" aria-label={parts.map((p) => `${p.n} ${p.label}`).join(", ")}>
              {parts.map(
                (p) =>
                  p.n > 0 && (
                    <Tooltip key={p.label} content={`${p.n.toLocaleString()} ${p.label}`}>
                      <div
                        className="h-full"
                        style={{
                          width: `${(p.n / total) * 100}%`,
                          background: p.color,
                        }}
                      />
                    </Tooltip>
                  ),
              )}
            </div>
            <div className="col-span-2 flex gap-3 tabular md:col-span-1 md:justify-end">
              {parts.map((p) => (
                <span key={p.label} className={cn(p.n === 0 && "text-muted")}>
                  <span className="mr-1 inline-block size-2 rounded-sm" style={{ background: p.color }} aria-hidden />
                  {p.n.toLocaleString()} {p.label}
                </span>
              ))}
            </div>
          </div>
        );
      })}
    </div>
  );
}

function ChangeTable({ changes }: { changes: Comparison["changes"] }) {
  return (
    <table className={tableCls}>
      <thead className="text-muted">
        <tr>
          <th className={cn(th, "text-left")}>Score</th>
          <th className={cn(th, "text-right")}>Worse</th>
          <th className={cn(th, "text-right")}>Same</th>
          <th className={cn(th, "text-right")}>Better</th>
        </tr>
      </thead>
      <tbody className="tabular">
        {changes.map((ch) => (
          <tr key={ch.name} className="border-t">
            <td className={cn(td, nameCell, "font-mono")}>{ch.name}</td>
            {ch.direction === "none" ? (
              <>
                <td className={cn(td, "text-right text-muted")}>{ch.changed} changed</td>
                <td className={cn(td, "text-right")}>{ch.same}</td>
                <td className={cn(td, "text-right text-muted")}>—</td>
              </>
            ) : (
              <>
                <td className={cn(td, "text-right", ch.worse > 0 && "text-danger")}>{ch.worse}</td>
                <td className={cn(td, "text-right")}>{ch.same}</td>
                <td className={cn(td, "text-right", ch.better > 0 && "text-good")}>{ch.better}</td>
              </>
            )}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

/** One card per group: a small chart per metric, A and B as two bars on its own scale, or a table. */
function MetricCard({ c, title, rows }: { c: Comparison; title: string; rows: MetricRow[] }) {
  const [view, setView] = useState<"chart" | "table">("chart");
  return (
    <Card title={title} right={<ViewToggle value={view} onChange={setView} />}>
      {view === "chart" ? (
        <div className="p-3">
          <MetricGrid rows={rows} />
        </div>
      ) : (
        <MetricTable c={c} rows={rows} />
      )}
    </Card>
  );
}

function MetricGrid({ rows }: { rows: MetricRow[] }) {
  return (
    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4">
      {rows.map((r, i) => (
        <div key={i} className="rounded-md border px-3 py-2.5">
          <div className="flex items-baseline justify-between gap-2 text-[12px]">
            <span className="min-w-0 truncate">{r.label}</span>
            {!r.labels && <Delta a={r.a} b={r.b} direction={r.direction} format={r.diff} />}
          </div>
          {r.labels ? <LabelBars a={r.labels[0]} b={r.labels[1]} /> : <PairBars r={r} />}
        </div>
      ))}
    </div>
  );
}

const SIDES = [
  { tag: "A", color: "var(--cat-1)" },
  { tag: "B", color: "var(--cat-2)" },
] as const;

function PairBars({ r }: { r: MetricRow }) {
  const vals = [r.a, r.b];
  const max = r.max ?? Math.max(...vals.map((v) => Math.abs(v ?? 0)));
  return (
    <div className="mt-2 flex flex-col gap-1.5">
      {SIDES.map((side, i) => {
        const v = vals[i];
        return (
          <div key={side.tag} className="flex items-center gap-2 text-[12px]">
            <span className="w-3 text-muted">{side.tag}</span>
            <div className="h-3 flex-1">
              {v !== undefined && max > 0 && (
                <div
                  className="h-3 rounded-r-[4px]"
                  style={{
                    width: `${Math.max((Math.abs(v) / max) * 100, v === 0 ? 0 : 1)}%`,
                    background: side.color,
                  }}
                />
              )}
            </div>
            <span className="w-16 shrink-0 text-right tabular">{v === undefined ? <span className="text-muted">—</span> : r.show(v)}</span>
          </div>
        );
      })}
    </div>
  );
}

// Slots 3 to 8: 1 and 2 already mean A and B on this page.
const LABEL_COLORS = Array.from({ length: 6 }, (_, i) => `var(--cat-${i + 3})`);

/** Label shares as one 100% bar per experiment, the same color per label on both. */
function LabelBars({ a, b }: { a?: ItemScoreSummary; b?: ItemScoreSummary }) {
  const totals = new Map<string, number>();
  for (const s of [a, b]) for (const l of s?.labels ?? []) totals.set(l.label, (totals.get(l.label) ?? 0) + l.count);
  const order = [...totals.entries()].sort((x, y) => y[1] - x[1]).map(([l]) => l);
  const shown = order.slice(0, LABEL_COLORS.length);
  const color = (l: string) => LABEL_COLORS[shown.indexOf(l)] ?? "var(--series-neutral)";
  return (
    <div className="mt-2 flex flex-col gap-1.5">
      {[a, b].map((s, i) => {
        const total = (s?.labels.reduce((n, l) => n + l.count, 0) ?? 0) + (s?.other_labels ?? 0);
        const segs = [
          ...(s?.labels ?? [])
            .filter((l) => shown.includes(l.label))
            .map((l) => ({
              label: l.label,
              n: l.count,
              color: color(l.label),
            })),
        ];
        const other = total - segs.reduce((n, x) => n + x.n, 0);
        if (other > 0)
          segs.push({
            label: "other",
            n: other,
            color: "var(--series-neutral)",
          });
        return (
          <div key={i} className="flex items-center gap-2 text-[12px]">
            <span className="w-3 text-muted">{SIDES[i].tag}</span>
            <div className="flex h-3 flex-1 gap-[2px] overflow-hidden rounded-[3px]">
              {total === 0 ? (
                <span className="text-muted">—</span>
              ) : (
                segs.map((x) => (
                  <Tooltip key={x.label} content={`${x.label}: ${x.n} (${Math.round((x.n / total) * 100)}%)`}>
                    <div
                      className="h-full"
                      style={{
                        width: `${(x.n / total) * 100}%`,
                        background: x.color,
                      }}
                    />
                  </Tooltip>
                ))
              )}
            </div>
            <span className="w-16 shrink-0 text-right tabular">{summaryText(s)}</span>
          </div>
        );
      })}
      <div className="flex flex-wrap gap-x-3 gap-y-0.5 text-[11px] text-muted">
        {shown.map((l) => (
          <span key={l} className="inline-flex items-center gap-1">
            <span className="size-2 rounded-sm" style={{ background: color(l) }} aria-hidden />
            {l}
          </span>
        ))}
      </div>
    </div>
  );
}

function MetricTable({ c, rows }: { c: Comparison; rows: MetricRow[] }) {
  return (
    <table className={tableCls}>
      <thead className="text-muted">
        <tr>
          <th className={cn(th, "text-left")} />
          <th className={cn(th, "text-right")}>
            <ExperimentName tag="A" e={c.a} />
          </th>
          <th className={cn(th, "text-right")}>
            <ExperimentName tag="B" e={c.b} />
          </th>
          <th className={cn(th, "text-right")}>Change</th>
        </tr>
      </thead>
      <tbody className="tabular">
        {rows.map((r, i) => (
          <tr key={i} className="border-t">
            <td className={cn(td, "w-full min-w-44")}>{r.label}</td>
            {r.labels ? (
              <>
                <td className={cn(td, "text-right")}>{summaryText(r.labels[0])}</td>
                <td className={cn(td, "text-right")}>{summaryText(r.labels[1])}</td>
                <td className={cn(td, "text-right text-muted")}>—</td>
              </>
            ) : (
              <>
                <td className={cn(td, "text-right")}>{r.a === undefined ? <span className="text-muted">—</span> : r.show(r.a)}</td>
                <td className={cn(td, "text-right")}>{r.b === undefined ? <span className="text-muted">—</span> : r.show(r.b)}</td>
                <td className={cn(td, "text-right")}>
                  <Delta a={r.a} b={r.b} direction={r.direction} format={r.diff} />
                </td>
              </>
            )}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

// ---------------------------------------------------------------- compare: items

function ExperimentName({ tag, e }: { tag: string; e: ExperimentSummary }) {
  return (
    <Link to={experimentPath(e.id)} className="inline-flex min-w-0 items-center hover:text-foreground hover:underline" title={e.name === e.id ? e.name : `${e.name} · run ${e.id}`}>
      <span className="mr-1 rounded bg-surface-2 px-1 text-[11px] font-semibold">{tag}</span>
      <span className="inline-block max-w-56 truncate align-bottom font-mono">{e.name}</span>
    </Link>
  );
}

/** One score of an item, a → b, colored by the score's direction. */
function PairScore({ a, b, direction }: { a?: Score; b?: Score; direction: ScoreDirection }) {
  if (!a && !b) return <span className="text-muted">—</span>;
  const x = scoreNumber(a);
  const y = scoreNumber(b);
  const good = better(x, y, direction);
  const show = (s?: Score) => (s ? [s.value !== undefined ? formatValue(s.value) : "", s.label ?? ""].filter(Boolean).join(" ") : "—");
  const same = show(a) === show(b);
  return (
    <span className={cn("inline-flex items-center gap-1", good === true && "text-good", good === false && "text-danger")}>
      {same ? (
        <span className="text-muted">{show(b)}</span>
      ) : (
        <>
          <span className={good === null ? "text-muted" : undefined}>{show(a)}</span>
          {good === true ? <ArrowUpRight className="size-3" /> : good === false ? <ArrowDownRight className="size-3" /> : <span className="text-muted">→</span>}
          <span className="font-medium">{show(b)}</span>
        </>
      )}
    </span>
  );
}

/** Rank choices: a label, and how its reverse reads. */
function rankOptions(names: string[]) {
  return [
    { value: "worse", label: "Most worse scores", reverse: null },
    { value: "better", label: "Most better scores", reverse: null },
    ...names.map((n) => ({
      value: `score:${n}`,
      label: `${n} change`,
      reverse: ["Worst first", "Best first"] as const,
    })),
    {
      value: "duration",
      label: "Duration change",
      reverse: ["Slower first", "Faster first"] as const,
    },
    {
      value: "cost",
      label: "Cost change",
      reverse: ["Costlier first", "Cheaper first"] as const,
    },
    { value: "item", label: "Item ID", reverse: ["A → Z", "Z → A"] as const },
  ];
}

function Items({
  c,
  sort,
  reverse,
  q,
  loading,
  onSort,
  onQuery,
  onMore,
  onMoreOnly,
}: {
  c: Comparison;
  sort: string;
  reverse: boolean;
  q: string;
  loading: boolean;
  onSort: (sort: string, reverse: boolean) => void;
  onQuery: (q: string) => void;
  onMore: () => void;
  onMoreOnly: () => void;
}) {
  const navigate = useNavigate();
  const dir = directionsOf(c);
  const names = [...new Set([...c.a.item_scores, ...c.b.item_scores].map((s) => s.name))].sort();
  const options = rankOptions(names);
  const current = options.find((o) => o.value === sort) ?? options[0];

  // The search box updates the URL once typing pauses.
  const [text, setText] = useState(q);
  useEffect(() => {
    if (text === q) return;
    const id = setTimeout(() => onQuery(text.trim()), 300);
    return () => clearTimeout(id);
  }, [text, q, onQuery]);

  return (
    <>
      <div className="flex flex-wrap items-center gap-2 text-[12px]">
        <span className="text-muted">Rank by</span>
        <Select
          ariaLabel="Rank the items by"
          value={current.value}
          onChange={(v) => onSort(v, false)}
          options={options.map((o) => ({ value: o.value, label: o.label }))}
          className="h-7 min-w-44 text-[12px]"
        />
        {current.reverse && (
          <div className="flex rounded-md border p-0.5" role="radiogroup" aria-label="Order">
            {current.reverse.map((label, i) => (
              <button
                key={label}
                role="radio"
                aria-checked={reverse === (i === 1)}
                onClick={() => onSort(current.value, i === 1)}
                className={cn("h-6 cursor-pointer rounded px-2", reverse === (i === 1) ? "bg-surface-2 font-medium" : "text-muted hover:text-foreground")}
              >
                {label}
              </button>
            ))}
          </div>
        )}
        <input
          type="search"
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder="Find an item ID"
          aria-label="Find an item ID"
          className="h-7 w-44 rounded-md border bg-background px-2 text-[12px] outline-none focus:border-accent"
        />
        {loading && <Loader2 className="size-3.5 animate-spin text-muted" />}
        <span className="ml-auto text-muted">
          {c.items.length.toLocaleString()} of {c.matched.toLocaleString()}
          {q ? ` matching “${q}”` : " items in both"}
        </span>
      </div>
      <Card title="Items in both" right={<span className="hidden text-[12px] text-muted md:inline">A → B, colored by each score's direction</span>}>
        {c.items.length === 0 ? (
          <Empty>{q ? `No item ID in both contains “${q}”.` : "No item ID is in both experiments."}</Empty>
        ) : (
          <table className={tableCls}>
            <thead className="text-muted">
              <tr>
                <th className={cn(th, "text-left")}>Item</th>
                <th className={cn(th, "text-left")}>Input</th>
                {names.map((n) => (
                  <th key={n} className={cn(th, "text-right font-mono")}>
                    {n}
                  </th>
                ))}
                <th className={cn(th, "text-right")}>Duration</th>
                <th className={cn(th, "text-right")}>Cost</th>
                <th className={cn(th, "text-left")}>Traces</th>
              </tr>
            </thead>
            <tbody className="tabular">
              {c.items.map((p) => {
                const da = p.a.trace.end_ns - p.a.trace.start_ns;
                const db = p.b.trace.end_ns - p.b.trace.start_ns;
                return (
                  <tr key={p.item} className="cursor-pointer border-t hover:bg-surface" onClick={() => navigate(`/traces/${p.b.trace.trace_id}`)}>
                    <td className={cn(td, "max-w-48 truncate font-mono")} title={p.item}>
                      {p.item}
                    </td>
                    <td className={cn(td, textCell)} title={p.b.input || p.a.input}>
                      {p.b.input || p.a.input || "—"}
                    </td>
                    {names.map((n) => (
                      <td key={n} className={cn(td, "text-right")}>
                        <PairScore a={p.a.scores.find((s) => s.name === n)} b={p.b.scores.find((s) => s.name === n)} direction={dir(n)} />
                      </td>
                    ))}
                    <td className={cn(td, "text-right")}>
                      <Tooltip content={`${formatDuration(da)} → ${formatDuration(db)}`}>
                        <span>
                          {formatDuration(db)} <Delta a={da} b={db} direction="lower" format={formatDuration} />
                        </span>
                      </Tooltip>
                    </td>
                    <td className={cn(td, "text-right")}>
                      <Tooltip content={`${formatCost(p.a.trace.cost)} → ${formatCost(p.b.trace.cost)}`}>
                        <span>
                          {formatCost(p.b.trace.cost)} <Delta a={p.a.trace.cost} b={p.b.trace.cost} direction="lower" format={formatCost} />
                        </span>
                      </Tooltip>
                    </td>
                    <td className={td} onClick={(e) => e.stopPropagation()}>
                      <span className="inline-flex items-center gap-2">
                        <TraceTag tag="A" t={p.a.trace} />
                        <TraceTag tag="B" t={p.b.trace} />
                      </span>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
        {c.items.length < c.matched && (
          <div className="flex justify-center border-t p-2">
            <Button onClick={onMore} disabled={loading}>
              Show {Math.min(PAGE, c.matched - c.items.length)} more
            </Button>
          </div>
        )}
      </Card>
      {(c.only_a_count > 0 || c.only_b_count > 0) && (
        <div className="grid grid-cols-1 items-start gap-4 lg:grid-cols-2">
          <OnlyCard tag="A" e={c.a} items={c.only_a} count={c.only_a_count} onMore={onMoreOnly} />
          <OnlyCard tag="B" e={c.b} items={c.only_b} count={c.only_b_count} onMore={onMoreOnly} />
        </div>
      )}
    </>
  );
}

/** A link to one side's trace, red when it failed. */
function TraceTag({ tag, t }: { tag: string; t: TraceSummary }) {
  return (
    <Link
      to={`/traces/${t.trace_id}`}
      className={cn(
        "inline-flex items-center gap-1 rounded border px-1.5 text-[11px] hover:bg-surface-2",
        t.status === "error" ? "border-danger/40 text-danger" : "text-muted hover:text-foreground",
      )}
      title={t.status === "error" ? `${tag} failed` : `Open ${tag}'s trace`}
    >
      {t.status === "error" && <AlertCircle className="size-3" />}
      {tag}
    </Link>
  );
}

function OnlyCard({ tag, e, items, count, onMore }: { tag: string; e: ExperimentSummary; items: ExperimentItem[]; count: number; onMore: () => void }) {
  const navigate = useNavigate();
  return (
    <Card
      title={
        <span className="inline-flex min-w-0 items-center gap-1">
          Only in <ExperimentName tag={tag} e={e} />
        </span>
      }
      right={<span className="text-[12px] text-muted">{count.toLocaleString()}</span>}
    >
      {items.length === 0 ? (
        <Empty>None.</Empty>
      ) : (
        <table className={tableCls}>
          <tbody className="tabular">
            {items.map((it) => (
              <tr key={it.item} className="cursor-pointer border-t first:border-t-0 hover:bg-surface" onClick={() => navigate(`/traces/${it.trace.trace_id}`)}>
                <td className={cn(td, "max-w-48 truncate font-mono")}>{it.item}</td>
                <td className={cn(td, nameCell, "text-muted")} title={it.input}>
                  {it.input || "—"}
                </td>
                <td className={td}>
                  <StatusCell status={it.trace.status} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {items.length < count && (
        <div className="flex justify-center border-t p-2">
          <Button onClick={onMore}>Show {Math.min(PAGE, count - items.length)} more</Button>
        </div>
      )}
    </Card>
  );
}
