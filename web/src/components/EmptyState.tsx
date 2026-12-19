import { useState } from "react";
import { Radio } from "lucide-react";
import { Link } from "react-router";
import { useAuth } from "@/lib/auth";
import { cn } from "@/lib/utils";
import { CopyButton } from "./bits";

/** Shown when no trace has arrived yet: a snippet to copy so the first trace arrives in a minute. */
export function EmptyState() {
  const origin = window.location.origin;
  const authOn = !!useAuth().data?.enabled;
  const snippets = {
    "Python · LangChain": {
      install: "pip install openinference-instrumentation-langchain opentelemetry-sdk opentelemetry-exporter-otlp-proto-http",
      code: `from opentelemetry.sdk.resources import Resource
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor
from opentelemetry.exporter.otlp.proto.http.trace_exporter import OTLPSpanExporter
from openinference.instrumentation.langchain import LangChainInstrumentor

provider = TracerProvider(resource=Resource.create({"service.name": "my-agent"}))
provider.add_span_processor(BatchSpanProcessor(OTLPSpanExporter("${origin}/v1/traces"${authOn ? `,
    headers={"Authorization": "Bearer <your API key>"}` : ""})))
LangChainInstrumentor().instrument(tracer_provider=provider)

# ...then run your LangChain code as usual.`,
    },
    "Any OTel SDK": {
      install: "",
      code: `export OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=${origin}/v1/traces
export OTEL_EXPORTER_OTLP_TRACES_PROTOCOL=http/protobuf
export OTEL_SERVICE_NAME=my-agent${authOn ? `
export OTEL_EXPORTER_OTLP_HEADERS=Authorization=Bearer%20<your API key>` : ""}`,
    },
  };
  type Tab = keyof typeof snippets;
  const [tab, setTab] = useState<Tab>("Python · LangChain");
  const s = snippets[tab];

  return (
    <div className="flex flex-1 items-start justify-center overflow-auto p-8">
      <div className="w-full max-w-2xl pt-10">
        <div className="mb-6 flex items-center gap-3">
          <span className="relative flex size-10 items-center justify-center rounded-xl bg-accent-soft text-accent">
            <Radio className="size-5" />
          </span>
          <div>
            <h1 className="text-lg font-semibold">Waiting for your first trace</h1>
            <p className="text-[13px] text-muted">
              Symod receives OpenTelemetry traces on <code className="font-mono text-foreground">{origin}/v1/traces</code>. Traces show up here
              live.
            </p>
          </div>
        </div>
        <div className="overflow-hidden rounded-lg border">
          <div className="flex border-b bg-surface px-2">
            {(Object.keys(snippets) as Tab[]).map((t) => (
              <button
                key={t}
                onClick={() => setTab(t)}
                className={cn(
                  "-mb-px cursor-pointer border-b-2 px-3 py-2 text-[13px] font-medium",
                  tab === t ? "border-accent text-foreground" : "border-transparent text-muted hover:text-foreground",
                )}
              >
                {t}
              </button>
            ))}
          </div>
          {s.install && <Code text={s.install} prompt />}
          <Code text={s.code} />
        </div>
        {authOn && (
          <p className="mt-4 text-[13px]">
            Authentication is on: create a key in{" "}
            <Link to="/settings/api-keys" className="font-medium text-accent hover:underline">
              Settings → API keys
            </Link>{" "}
            and put it in place of <code className="font-mono">&lt;your API key&gt;</code>.
          </p>
        )}
        <p className="mt-4 text-[12px] text-muted">
          Supports OpenInference instrumentors (LangChain, LlamaIndex, OpenAI, Anthropic, LiteLLM…). Spans from other instrumentors are kept and
          shown as generic spans.
        </p>
      </div>
    </div>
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
