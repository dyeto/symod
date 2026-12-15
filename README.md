# Symod

Lightweight, self-hosted tracing for LLM apps and agents. One binary, one SQLite file, one port.

symod receives OpenTelemetry traces (OTLP/HTTP) and shows every LLM call, tool call and retrieval as a timeline built for agent loops.

> **Status:** MVP. Works locally; APIs and storage may still change.

## Quick start

Requirements: Go 1.23+ and Node 20.19+.

```sh
make build        # builds bin/symod with the UI embedded
./bin/symod       # http://localhost:8338
```

In another terminal, send some example traces:

```sh
make seed
```

Then open <http://localhost:8338>.

### With Docker

```sh
make docker       # builds symod:dev
make docker-run   # http://localhost:8338, data kept in the symod-data volume
```

Or use the image CI publishes on every push to `main` (linux/amd64 and arm64):

```sh
docker run --rm -p 8338:8338 -v symod-data:/data ghcr.io/dyeto/symod:latest
```

## Send traces from your app

symod reads [OpenInference](https://github.com/Arize-ai/openinference) attributes. Example with LangChain:

```sh
pip install openinference-instrumentation-langchain opentelemetry-sdk opentelemetry-exporter-otlp-proto-http
```

```python
from opentelemetry.sdk.resources import Resource
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor
from opentelemetry.exporter.otlp.proto.http.trace_exporter import OTLPSpanExporter
from openinference.instrumentation.langchain import LangChainInstrumentor

provider = TracerProvider(resource=Resource.create({"service.name": "my-agent"}))
provider.add_span_processor(BatchSpanProcessor(OTLPSpanExporter("http://localhost:8338/v1/traces")))
LangChainInstrumentor().instrument(tracer_provider=provider)
```

Any OpenTelemetry SDK works by pointing its exporter at symod:

```sh
export OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=http://localhost:8338/v1/traces
export OTEL_EXPORTER_OTLP_TRACES_PROTOCOL=http/protobuf
```

Spans without OpenInference attributes are kept and shown as generic spans. `service.name` is used as the project.

## Configuration

Environment variables only:

| Variable      | Default                                      | Description                    |
|---------------|----------------------------------------------|--------------------------------|
| `SYMOD_PORT`  | `8338`                                       | Port for ingest, API and UI    |
| `SYMOD_HOST`  | `127.0.0.1` (`0.0.0.0` in Docker)            | Interface to listen on         |
| `SYMOD_DB`    | `./symod.db` (`/data/symod.db` in Docker)    | SQLite database file           |

Limits: OTLP requests over 10 MB are rejected (HTTP 413). Inputs, outputs and message contents over 1 MB are truncated and marked as such in the UI.

## Security

**symod has no authentication yet.** Anyone who can reach its port can send traces and read every prompt and response. By default it only listens on `127.0.0.1`. Run it locally or on a private network, or put it behind an authenticating proxy. Do not expose it to the internet.

symod sends no telemetry and makes no outbound connections.

## Development

```sh
make dev     # Go server on :8338 + Vite dev server with live reload on :5173
make test    # Go tests + UI type check
make seed    # send fixtures (testdata/otlp) to a running symod
make help    # all targets
```

Layout: `cmd/symod` (entry point), `internal/ingest` (OTLP decoding, OpenInference adapter), `internal/store` (SQLite, batched writer), `internal/api` (REST API), `web/` (React UI). See [ARCHI.md](ARCHI.md) and [DESIGN.md](DESIGN.md).

## License

[Apache-2.0](LICENSE)
