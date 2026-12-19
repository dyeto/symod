import type { ReactNode } from "react";
import { Radio } from "lucide-react";
import { Link } from "react-router";
import { useAuth } from "@/lib/auth";
import { cn } from "@/lib/utils";
import { DOCS, SDK_INSTALL, sdkRegister } from "@/lib/sdk";
import { CopyButton } from "./bits";

/** Shown when no trace has arrived yet: the SDK to install so the first trace arrives in a minute. */
export function EmptyState() {
  const origin = window.location.origin;
  const authOn = !!useAuth().data?.enabled;
  const code = `${sdkRegister(origin, authOn)}

# ...then run your LangChain code as usual.`;

  return (
    <div className="flex flex-1 items-start justify-center overflow-auto p-8">
      <div className="w-full max-w-2xl pt-10">
        <div className="mb-6 flex items-center gap-3">
          <span className="relative flex size-10 items-center justify-center rounded-xl bg-accent-soft text-accent">
            <Radio className="size-5" />
          </span>
          <div>
            <h1 className="text-lg font-semibold">Waiting for your first trace</h1>
            <p className="text-[13px] text-muted">Install the Python SDK and register it before your agent runs. Traces show up here live.</p>
          </div>
        </div>
        <div className="overflow-hidden rounded-lg border">
          <Code text={SDK_INSTALL} prompt />
          <Code text={code} />
        </div>
        <AuthNote />
        <p className="mt-4 text-[12px] text-muted">
          For the OpenAI or Anthropic SDK, install <code className="font-mono">symod[openai]</code> or <code className="font-mono">symod[anthropic]</code>.{" "}
          <DocsLink anchor="send-traces-from-your-app">Another language, or plain OpenTelemetry</DocsLink>: Symod receives OTLP traces on{" "}
          <code className="font-mono">{origin}/v1/traces</code>.
        </p>
      </div>
    </div>
  );
}

/** When auth is on: where to get the key the snippet needs. */
export function AuthNote() {
  if (!useAuth().data?.enabled) return null;
  return (
    <p className="mt-4 text-[13px]">
      Authentication is on: create a key in{" "}
      <Link to="/settings/api-keys" className="font-medium text-accent hover:underline">
        Settings → API keys
      </Link>{" "}
      and put it in place of <code className="font-mono">&lt;your API key&gt;</code>.
    </p>
  );
}

/** A link to a section of the README on GitHub. */
export function DocsLink({ anchor, children }: { anchor: string; children: ReactNode }) {
  return (
    <a href={`${DOCS}#${anchor}`} target="_blank" rel="noreferrer" className="text-accent hover:underline">
      {children}
    </a>
  );
}

export function Code({ text, prompt }: { text: string; prompt?: boolean }) {
  return (
    <div className="group relative border-b last:border-b-0">
      <pre className={cn("overflow-x-auto p-4 pr-12 font-mono text-[12px] leading-5", prompt && "break-all whitespace-pre-wrap")}>
        {prompt && <span className="text-muted select-none">$ </span>}
        {text}
      </pre>
      <CopyButton text={text} className="absolute top-2.5 right-2.5" />
    </div>
  );
}
