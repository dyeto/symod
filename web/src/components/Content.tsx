// Renders span content: chat messages, tool calls, documents, JSON or text.
import { Wrench, CornerDownRight } from "lucide-react";
import { useState, type ReactNode } from "react";
import type { Message, ToolCall } from "@/lib/api";
import { cn, formatBytes, tryParseJSON } from "@/lib/utils";
import { CopyButton } from "./bits";
import { JsonView } from "./JsonView";

/** A labeled block with a copy button. */
export function Section({ title, extra, copy, children }: { title: string; extra?: ReactNode; copy?: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2">
      <div className="flex items-center gap-2">
        <h3 className="text-[11px] font-semibold tracking-wide text-muted uppercase">{title}</h3>
        {extra}
        <div className="flex-1" />
        {copy !== undefined && <CopyButton text={copy} label={`Copy ${title.toLowerCase()}`} />}
      </div>
      {children}
    </section>
  );
}

/** Shows text as a JSON tree when it parses as JSON, else as preformatted text. */
export function TextOrJson({ text, mime, openDepth }: { text: string; mime?: string; openDepth?: number }) {
  const json = mime === "text/plain" ? undefined : tryParseJSON(text);
  if (json !== undefined) {
    return (
      <div className="rounded-md border bg-surface p-2">
        <JsonView value={json} openDepth={openDepth} />
      </div>
    );
  }
  return (
    <pre className="rounded-md border bg-surface p-3 font-mono text-[12px] leading-5 break-words whitespace-pre-wrap">
      <LongText text={text} />
    </pre>
  );
}

const PREVIEW_CHARS = 20_000;

/** Renders long text in part first, so huge payloads do not slow the page down. */
export function LongText({ text }: { text: string }) {
  const [all, setAll] = useState(false);
  if (all || text.length <= PREVIEW_CHARS) return <>{text}</>;
  return (
    <>
      {text.slice(0, PREVIEW_CHARS)}
      <span className="text-muted">…</span>
      <span className="mt-3 flex font-sans">
        <button
          type="button"
          onClick={() => setAll(true)}
          className="cursor-pointer rounded-md border bg-background px-2.5 py-1 text-[12px] font-medium hover:bg-surface-2"
        >
          Show all ({formatBytes(new Blob([text]).size)})
        </button>
      </span>
    </>
  );
}

const roleStyle: Record<string, string> = {
  system: "border-dashed bg-transparent",
  user: "bg-surface",
  human: "bg-surface",
  assistant: "bg-accent-soft border-accent/25",
  ai: "bg-accent-soft border-accent/25",
  tool: "bg-kind-tool/8 border-kind-tool/30",
  function: "bg-kind-tool/8 border-kind-tool/30",
};

export function Messages({ messages }: { messages: Message[] }) {
  return (
    <div className="flex flex-col gap-2">
      {messages.map((m, i) => (
        <MessageBubble key={i} m={m} />
      ))}
    </div>
  );
}

function MessageBubble({ m }: { m: Message }) {
  const role = m.role || "message";
  const isTool = role === "tool" || role === "function";
  return (
    <div className={cn("rounded-lg border px-3 py-2", roleStyle[role] ?? "bg-surface")}>
      <div className="mb-1 flex items-center gap-2 text-[11px] font-semibold tracking-wide text-muted uppercase">
        {isTool && <Wrench className="size-3 text-kind-tool" />}
        {role}
        {m.name && <span className="font-mono normal-case">{m.name}</span>}
        {m.tool_call_id && <span className="font-mono font-normal normal-case">← {m.tool_call_id}</span>}
        <div className="flex-1" />
        {m.content && <CopyButton text={m.content} className="-my-1 size-5" />}
      </div>
      {m.content &&
        (isTool && tryParseJSON(m.content) !== undefined ? (
          <JsonView value={tryParseJSON(m.content)} openDepth={1} />
        ) : (
          <div className="text-[13px] leading-relaxed break-words whitespace-pre-wrap">
            <LongText text={m.content} />
          </div>
        ))}
      {m.tool_calls && m.tool_calls.length > 0 && (
        <div className={cn("flex flex-col gap-1.5", m.content && "mt-2")}>
          {m.tool_calls.map((c, i) => (
            <ToolCallView key={c.id ?? i} call={c} />
          ))}
        </div>
      )}
    </div>
  );
}

/** A tool call rendered as name(args), with the result when known. */
export function ToolCallView({ call, result }: { call: ToolCall; result?: string }) {
  const args = tryParseJSON(call.arguments);
  return (
    <div className="rounded-md border border-kind-tool/30 bg-background">
      <div className="flex items-center gap-1.5 px-2.5 py-1.5 font-mono text-[12px]">
        <Wrench className="size-3 shrink-0 text-kind-tool" />
        <span className="flex min-w-0 items-baseline">
          <span className="shrink-0 font-medium text-kind-tool">{call.name}</span>
          <span className="text-muted">(</span>
          {args === undefined ? <span className="truncate">{call.arguments}</span> : <InlineArgs value={args} />}
          <span className="text-muted">)</span>
        </span>
        {call.id && <span className="ml-auto pl-2 text-[11px] text-muted">{call.id}</span>}
      </div>
      {result !== undefined && (
        <div className="flex gap-1.5 border-t border-kind-tool/20 px-2.5 py-1.5 font-mono text-[12px]">
          <CornerDownRight className="mt-0.5 size-3 shrink-0 text-muted" />
          <span className="break-all">{result}</span>
        </div>
      )}
    </div>
  );
}

/** Compact one-line rendering of tool arguments: city="Paris", days=3. */
export function InlineArgs({ value }: { value: unknown }) {
  if (value === null || typeof value !== "object" || Array.isArray(value)) {
    return <span className="truncate">{JSON.stringify(value)}</span>;
  }
  const entries = Object.entries(value as Record<string, unknown>);
  return (
    <span className="min-w-0 truncate">
      {entries.map(([k, v], i) => (
        <span key={k}>
          <span className="text-muted">{k}=</span>
          <span>{JSON.stringify(v)}</span>
          {i < entries.length - 1 && <span className="text-muted">, </span>}
        </span>
      ))}
    </span>
  );
}

export function Documents({ docs }: { docs: { id?: string; content?: string; score?: number }[] }) {
  return (
    <div className="flex flex-col gap-2">
      {docs.map((d, i) => (
        <div key={d.id ?? i} className="rounded-md border bg-surface px-3 py-2">
          <div className="mb-1 flex items-center gap-2 font-mono text-[11px] text-muted">
            <span>#{i + 1}</span>
            {d.id && <span>{d.id}</span>}
            {d.score !== undefined && d.score !== 0 && (
              <span className="ml-auto inline-flex items-center gap-1.5">
                <span className="h-1 w-12 overflow-hidden rounded-full bg-surface-2">
                  <span className="block h-full bg-kind-retriever" style={{ width: `${Math.min(1, Math.max(0, d.score)) * 100}%` }} />
                </span>
                {d.score.toFixed(2)}
              </span>
            )}
          </div>
          <div className="text-[13px] leading-relaxed whitespace-pre-wrap">
            <LongText text={d.content ?? ""} />
          </div>
        </div>
      ))}
    </div>
  );
}
