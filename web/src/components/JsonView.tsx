import { ChevronRight } from "lucide-react";
import { useState } from "react";
import { cn } from "@/lib/utils";

/** Collapsible JSON tree. Objects and arrays deeper than openDepth start collapsed. */
export function JsonView({ value, openDepth = 2, className }: { value: unknown; openDepth?: number; className?: string }) {
  return (
    <div className={cn("font-mono text-[12px] leading-5", className)}>
      <Node value={value} depth={0} openDepth={openDepth} />
    </div>
  );
}

function Node({ name, value, depth, openDepth, last = true }: { name?: string; value: unknown; depth: number; openDepth: number; last?: boolean }) {
  const isArr = Array.isArray(value);
  const isObj = value !== null && typeof value === "object";
  const [open, setOpen] = useState(depth < openDepth);
  const key = name !== undefined && <span className="text-kind-chain">{JSON.stringify(name)}</span>;
  const comma = last ? "" : ",";

  if (!isObj) {
    return (
      <div className="pl-4 break-words whitespace-pre-wrap">
        {key}
        {key && <span className="text-muted">: </span>}
        <Scalar value={value} />
        <span className="text-muted">{comma}</span>
      </div>
    );
  }
  const entries = isArr ? (value as unknown[]).map((v, i) => [String(i), v] as const) : Object.entries(value as object);
  const [openCh, closeCh] = isArr ? ["[", "]"] : ["{", "}"];
  if (entries.length === 0) {
    return (
      <div className="pl-4">
        {key}
        {key && <span className="text-muted">: </span>}
        <span className="text-muted">
          {openCh}
          {closeCh}
          {comma}
        </span>
      </div>
    );
  }
  return (
    <div className="relative">
      <button
        type="button"
        onClick={() => setOpen(!open)}
        className="flex w-full cursor-pointer items-start text-left hover:bg-surface-2/60"
        aria-expanded={open}
      >
        <ChevronRight className={cn("mt-1 size-3 shrink-0 text-muted transition-transform", open && "rotate-90")} />
        <span className="pl-1">
          {key}
          {key && <span className="text-muted">: </span>}
          <span className="text-muted">{openCh}</span>
          {!open && (
            <span className="text-muted">
              {" "}
              {entries.length} {isArr ? (entries.length === 1 ? "item" : "items") : entries.length === 1 ? "key" : "keys"} {closeCh}
              {comma}
            </span>
          )}
        </span>
      </button>
      {open && (
        <>
          <div className="ml-[5px] border-l border-border/70 pl-2">
            {entries.map(([k, v], i) => (
              <Node key={k} name={isArr ? undefined : k} value={v} depth={depth + 1} openDepth={openDepth} last={i === entries.length - 1} />
            ))}
          </div>
          <div className="pl-4 text-muted">
            {closeCh}
            {comma}
          </div>
        </>
      )}
    </div>
  );
}

function Scalar({ value }: { value: unknown }) {
  if (value === null) return <span className="text-muted">null</span>;
  switch (typeof value) {
    case "string":
      return <span className="text-kind-retriever">{JSON.stringify(value)}</span>;
    case "number":
    case "bigint":
      return <span className="text-kind-tool">{String(value)}</span>;
    case "boolean":
      return <span className="text-kind-llm">{String(value)}</span>;
    default:
      return <span>{String(value)}</span>;
  }
}
