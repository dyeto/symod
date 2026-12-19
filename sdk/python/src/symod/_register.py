"""register(): an OpenTelemetry tracer provider that exports to Symod."""

from __future__ import annotations

import logging
import os
import warnings
from dataclasses import dataclass
from importlib.metadata import entry_points

from opentelemetry import trace
from opentelemetry.exporter.otlp.proto.http.trace_exporter import OTLPSpanExporter
from opentelemetry.sdk.resources import SERVICE_NAME, Resource
from opentelemetry.context import Context
from opentelemetry.sdk.trace import ReadableSpan, Span, SpanProcessor, TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor, SimpleSpanProcessor

log = logging.getLogger("symod")

DEFAULT_BASE_URL = "http://localhost:8338"

# Paths that mean the server's URL was meant: a Phoenix-style exporter URL.
_API_SUFFIXES = ("/v1/traces", "/v1/scores", "/v1")


@dataclass
class _Config:
    base_url: str
    api_key: str | None
    provider: TracerProvider


_config: _Config | None = None


class _Switch(SpanProcessor):
    """The exporting processor, replaced when register() is called again."""

    def __init__(self, inner: SpanProcessor):
        self.inner = inner

    def on_start(self, span: Span, parent_context: Context | None = None) -> None:
        self.inner.on_start(span, parent_context)

    def on_end(self, span: ReadableSpan) -> None:
        self.inner.on_end(span)

    def shutdown(self) -> None:
        self.inner.shutdown()

    def force_flush(self, timeout_millis: int = 30_000) -> bool:
        return self.inner.force_flush(timeout_millis)


_switch: _Switch | None = None


def _base_url(url: str) -> str:
    """The server's URL: without a trailing slash nor an API path."""
    url = url.rstrip("/")
    for suffix in _API_SUFFIXES:
        if url.endswith(suffix):
            base = url[: -len(suffix)]
            warnings.warn(f"symod: base_url ends with {suffix}: using {base}", stacklevel=3)
            return base
    return url


def register(
    base_url: str | None = None,
    api_key: str | None = None,
    project: str | None = None,
    auto_instrument: bool = True,
    batch: bool = True,
) -> TracerProvider:
    """Send traces to Symod and return the tracer provider.

    ``base_url`` is the Symod server's URL (the one of its UI), possibly
    behind a path prefix. Sets an OTLP/HTTP exporter to
    ``<base_url>/v1/traces`` with the API key,
    ``service.name`` to the project, makes the provider the global one, and
    turns on the OpenInference instrumentations that are installed
    (``pip install symod[langchain]``, ``symod[openai]``...).

    Each argument left out is read from ``SYMOD_BASE_URL``, ``SYMOD_API_KEY``
    and ``SYMOD_PROJECT``. The URL defaults to http://localhost:8338, and a
    trailing ``/v1/traces``, ``/v1/scores`` or ``/v1`` is dropped with a warning;
    without a project, OpenTelemetry's ``service.name`` applies (``OTEL_SERVICE_NAME``).
    With ``batch=False`` each span is sent when it ends: slower, for scripts
    that must not lose a span.

    Calling it again (a notebook cell run twice, another project) keeps the
    same provider and changes where the spans started from then on go.
    """
    global _config, _switch
    base_url = _base_url(base_url or os.environ.get("SYMOD_BASE_URL") or DEFAULT_BASE_URL)
    api_key = api_key or os.environ.get("SYMOD_API_KEY") or None
    project = project or os.environ.get("SYMOD_PROJECT") or None

    resource = Resource.create({SERVICE_NAME: project} if project else {})
    headers = {"Authorization": f"Bearer {api_key}"} if api_key else None
    exporter = OTLPSpanExporter(endpoint=f"{base_url}/v1/traces", headers=headers)
    processor = BatchSpanProcessor(exporter) if batch else SimpleSpanProcessor(exporter)

    if _config is None or _switch is None:
        _switch = _Switch(processor)
        provider = TracerProvider(resource=resource)
        provider.add_span_processor(_switch)
        # OpenTelemetry keeps the first global provider it is given.
        if not isinstance(trace.get_tracer_provider(), trace.ProxyTracerProvider):
            log.warning(
                "symod: a global tracer provider is already set; Symod gets its own spans and those of "
                "the OpenInference instrumentations, not those of other tracers"
            )
        trace.set_tracer_provider(provider)
    else:
        # Same provider: tracers made from now on get the new resource.
        provider = _config.provider
        old, _switch.inner = _switch.inner, processor
        old.shutdown()  # sends what it holds
        _set_resource(provider, resource)
    _config = _Config(base_url=base_url, api_key=api_key, provider=provider)

    if auto_instrument:
        _instrument(provider)
    return provider


def _set_resource(provider: TracerProvider, resource: Resource) -> None:
    """Changes the project of spans started from now on. The OpenTelemetry SDK
    has no public way to do it: this sets the provider's and its tracers'."""
    provider._resource = resource
    for tracer in getattr(provider, "_tracers", {}).values():
        if hasattr(tracer, "_set_resource"):
            tracer._set_resource(resource)
        else:
            tracer.resource = resource


def _instrument(provider: TracerProvider) -> None:
    """Turns on every installed OpenInference instrumentation."""
    for ep in entry_points(group="openinference_instrumentor"):
        try:
            instrumentor = ep.load()()
            if instrumentor.is_instrumented_by_opentelemetry:
                instrumentor.uninstrument()
            instrumentor.instrument(tracer_provider=provider)
            log.debug("symod: instrumented %s", ep.name)
        except Exception as e:  # a broken instrumentation must not stop the app
            log.warning("symod: could not instrument %s: %s", ep.name, e)


def config() -> _Config:
    """The registered configuration; register() with the defaults if needed."""
    if _config is None:
        register()
    assert _config is not None
    return _config


def flush(timeout_millis: int = 30_000) -> bool:
    """Sends the spans still buffered. Returns False if it timed out."""
    if _config is None:
        return True
    return _config.provider.force_flush(timeout_millis)
