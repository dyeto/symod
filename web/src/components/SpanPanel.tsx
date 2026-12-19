import { AlertCircle } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import type { Score, Span, TraceSummary } from "@/lib/api";
import { cn, formatAbsolute, formatCost, formatDuration } from "@/lib/utils";
import { CopyButton, KindBadge, TruncatedBadge } from "./bits";
import { Documents, Messages, Section, TextOrJson, ToolCallView } from "./Content";
import { JsonView } from "./JsonView";
import { ScoreChips } from "./ScoreChips";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "./ui/tabs";

type Tab = "input" | "output" | "attributes" | "events";

export function SpanPanel({ span, trace, spans, scores = [] }: { span: Span; trace: TraceSummary; spans: Span[]; scores?: Score[] }) {
  const p = span.payload;
  const events = p.events ?? [];
  const [tab, setTab] = useState<Tab>("input");
  // Keep the tab when moving between spans, unless the new span lacks it.
  useEffect(() => {
    if (tab === "events" && events.length === 0) setTab("input");
  }, [span.span_id]); // eslint-disable-line react-hooks/exhaustive-deps

  const exception = events.find((e) => e.name === "exception");
  const stack = exception?.attributes?.["exception.stacktrace"];
  const parent = spans.find((s) => s.span_id === span.parent_id);

  return (
    <div className="flex h-full flex-col">
      <div className="shrink-0 border-b px-4 pt-3 pb-3">
        <div className="flex items-center gap-2">
          <KindBadge kind={span.kind} />
          <h2 className={cn("truncate text-[15px] font-semibold", span.kind === "tool" && "font-mono text-[14px]")}>
            {span.kind === "tool" ? (p.tool?.name ?? span.name) : span.name}
          </h2>
          <div className="flex-1" />
          <span className="font-mono text-[11px] text-muted">{span.span_id}</span>
          <CopyButton text={span.span_id} className="size-5" label="Copy span ID" />
        </div>
        <div className="mt-2 flex flex-wrap gap-x-5 gap-y-1 text-[12px]">
          <Meta label="Duration">{formatDuration(span.end_ns - span.start_ns)}</Meta>
          <Meta label="Start">+{formatDuration(span.start_ns - trace.start_ns)}</Meta>
          {span.model && (
            <Meta label="Model">
              <span className="font-mono">{span.model}</span>
            </Meta>
          )}
          {(span.tokens_in > 0 || span.tokens_out > 0) && (
            <Meta label="Tokens">
              {span.tokens_in.toLocaleString()} in · {span.tokens_out.toLocaleString()} out
              {!!span.cache_read && <span className="text-muted"> ({span.cache_read.toLocaleString()} cached)</span>}
            </Meta>
          )}
          {span.cost !== undefined && <Meta label="Cost">{formatCost(span.cost)}</Meta>}
          {span.service !== trace.service && <Meta label="Service">{span.service}</Meta>}
        </div>
        <ScoreChips scores={scores} className="mt-2" />
        {span.status === "error" && (
          <div className="mt-3 rounded-md border border-danger/30 bg-danger-soft px-3 py-2 text-[13px]">
            <div className="flex items-center gap-1.5 font-medium text-danger">
              <AlertCircle className="size-3.5" />
              {span.status_message || "Error"}
            </div>
            {typeof stack === "string" && (
              <pre className="mt-2 max-h-48 overflow-auto font-mono text-[11px] leading-4 whitespace-pre-wrap text-foreground/80">{stack}</pre>
            )}
          </div>
        )}
      </div>

      <Tabs value={tab} onValueChange={(v) => setTab(v as Tab)} className="flex min-h-0 flex-1 flex-col">
        <TabsList className="shrink-0">
          <TabsTrigger value="input">
            Input
            {(p.truncated?.input || p.truncated?.messages_in) && <Dot />}
          </TabsTrigger>
          <TabsTrigger value="output">
            Output
            {(p.truncated?.output || p.truncated?.messages_out || p.truncated?.documents) && <Dot />}
          </TabsTrigger>
          <TabsTrigger value="attributes">Attributes</TabsTrigger>
          {events.length > 0 && (
            <TabsTrigger value="events">
              Events <span className="rounded bg-surface-2 px-1 text-[10px] tabular">{events.length}</span>
            </TabsTrigger>
          )}
        </TabsList>
        <div className="min-h-0 flex-1 overflow-auto">
          <TabsContent value="input" className="flex flex-col gap-5 p-4">
            <InputView span={span} />
          </TabsContent>
          <TabsContent value="output" className="flex flex-col gap-5 p-4">
            <OutputView span={span} />
          </TabsContent>
          <TabsContent value="attributes" className="p-4">
            <AttributesView span={span} parentName={parent?.name} />
          </TabsContent>
          <TabsContent value="events" className="flex flex-col gap-3 p-4">
            {events.map((e, i) => (
              <div key={i} className="rounded-md border p-3">
                <div className="mb-2 flex items-center gap-2 text-[13px]">
                  <span className={cn("font-medium", e.name === "exception" && "text-danger")}>{e.name}</span>
                  <span className="text-[12px] text-muted tabular">+{formatDuration(e.time_ns - trace.start_ns)}</span>
                </div>
                {e.attributes && <KeyValues values={e.attributes} />}
              </div>
            ))}
          </TabsContent>
        </div>
      </Tabs>
    </div>
  );
}

function Meta({ label, children }: { label: string; children: ReactNode }) {
  return (
    <span className="inline-flex items-baseline gap-1.5">
      <span className="text-muted">{label}</span>
      <span className="tabular">{children}</span>
    </span>
  );
}

function Dot() {
  return <span className="size-1.5 rounded-full bg-kind-tool" aria-label="truncated" />;
}

function Empty({ children }: { children: ReactNode }) {
  return <p className="text-[13px] text-muted">{children}</p>;
}

function InputView({ span }: { span: Span }) {
  const p = span.payload;
  const t = p.truncated ?? {};
  // OpenInference sends only the role of LangChain messages given as dicts: the raw input has the text.
  const noText = p.messages_in?.every((m) => !m.content && !m.tool_calls?.length);
  if (p.messages_in?.length && !(noText && p.input)) {
    return (
      <Section title="Messages" extra={t.messages_in ? <TruncatedBadge size={t.messages_in} /> : null}>
        <Messages messages={p.messages_in} />
      </Section>
    );
  }
  if (span.kind === "tool" && p.tool) {
    return (
      <>
        <Section title="Call" copy={p.input}>
          <ToolCallView call={{ name: p.tool.name, arguments: p.input }} />
          {p.tool.description && <p className="text-[13px] text-muted">{p.tool.description}</p>}
        </Section>
        {p.input && (
          <Section title="Arguments" copy={p.input} extra={t.input ? <TruncatedBadge size={t.input} /> : null}>
            <TextOrJson text={p.input} mime={p.input_mime} />
          </Section>
        )}
        {p.tool.parameters && (
          <Section title="Parameters schema" copy={p.tool.parameters}>
            <TextOrJson text={p.tool.parameters} />
          </Section>
        )}
      </>
    );
  }
  if (p.input) {
    return (
      <Section title="Input" copy={p.input} extra={t.input ? <TruncatedBadge size={t.input} /> : null}>
        <TextOrJson text={p.input} mime={p.input_mime} openDepth={noText ? 4 : undefined} />
      </Section>
    );
  }
  return <Empty>No input recorded for this span.</Empty>;
}

function OutputView({ span }: { span: Span }) {
  const p = span.payload;
  const t = p.truncated ?? {};
  const parts: ReactNode[] = [];
  if (p.messages_out?.length) {
    parts.push(
      <Section key="m" title="Messages" extra={t.messages_out ? <TruncatedBadge size={t.messages_out} /> : null}>
        <Messages messages={p.messages_out} />
      </Section>,
    );
  }
  if (p.documents?.length) {
    parts.push(
      <Section key="d" title={`Documents (${p.documents.length})`} extra={t.documents ? <TruncatedBadge size={t.documents} /> : null}>
        <Documents docs={p.documents} />
      </Section>,
    );
  }
  // For LLM spans the output value usually repeats the output messages.
  if (p.output && !p.messages_out?.length) {
    parts.push(
      <Section key="o" title="Output" copy={p.output} extra={t.output ? <TruncatedBadge size={t.output} /> : null}>
        <TextOrJson text={p.output} mime={p.output_mime} />
      </Section>,
    );
  }
  if (parts.length === 0) {
    return <Empty>{span.status === "error" ? "No output: this span failed." : "No output recorded for this span."}</Empty>;
  }
  return <>{parts}</>;
}

function AttributesView({ span, parentName }: { span: Span; parentName?: string }) {
  const meta: Record<string, unknown> = {
    "span.id": span.span_id,
    "span.parent_id": span.parent_id ? `${span.parent_id}${parentName ? ` (${parentName})` : ""}` : "(root)",
    "trace.id": span.trace_id,
    "service.name": span.service,
    "span.kind": span.kind,
    "span.start": formatAbsolute(span.start_ns),
    "span.status": span.status,
  };
  const attrs = span.payload.attributes ?? {};
  return (
    <div className="flex flex-col gap-5">
      <Section title="Span">
        <KeyValues values={meta} />
      </Section>
      <Section title={`Attributes (${Object.keys(attrs).length})`} copy={JSON.stringify(attrs, null, 2)}>
        {Object.keys(attrs).length ? <KeyValues values={attrs} /> : <Empty>No other attributes.</Empty>}
      </Section>
    </div>
  );
}

function KeyValues({ values }: { values: Record<string, unknown> }) {
  const keys = Object.keys(values).sort();
  return (
    <div className="overflow-hidden rounded-md border">
      {keys.map((k) => {
        const v = values[k];
        const complex = v !== null && typeof v === "object";
        const parsed = typeof v === "string" ? tryJSONObject(v) : undefined;
        return (
          <div key={k} className="grid grid-cols-[minmax(140px,35%)_1fr] border-b text-[12px] last:border-b-0">
            <div className="truncate border-r bg-surface px-2.5 py-1.5 font-mono text-muted" title={k}>
              {k}
            </div>
            <div className="min-w-0 px-2.5 py-1.5 font-mono break-words whitespace-pre-wrap">
              {complex ? <JsonView value={v} openDepth={1} /> : parsed !== undefined ? <JsonView value={parsed} openDepth={1} /> : String(v)}
            </div>
          </div>
        );
      })}
    </div>
  );
}

function tryJSONObject(s: string): unknown | undefined {
  const t = s.trim();
  if (!t.startsWith("{") && !t.startsWith("[")) return undefined;
  try {
    return JSON.parse(t);
  } catch {
    return undefined;
  }
}
