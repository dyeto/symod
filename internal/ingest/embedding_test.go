package ingest

import (
	"strings"
	"testing"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/dyeto/symod/internal/model"
)

func kv(k string, v any) *commonpb.KeyValue {
	var av *commonpb.AnyValue
	switch t := v.(type) {
	case string:
		av = &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: t}}
	case int:
		av = &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: int64(t)}}
	case []float64:
		vals := make([]*commonpb.AnyValue, len(t))
		for i, f := range t {
			vals[i] = &commonpb.AnyValue{Value: &commonpb.AnyValue_DoubleValue{DoubleValue: f}}
		}
		av = &commonpb.AnyValue{Value: &commonpb.AnyValue_ArrayValue{ArrayValue: &commonpb.ArrayValue{Values: vals}}}
	}
	return &commonpb.KeyValue{Key: k, Value: av}
}

func embeddingSpan(model, request string, vec []float64, output string) *tracepb.Span {
	return &tracepb.Span{
		TraceId: make([]byte, 16), SpanId: []byte{0, 0, 0, 0, 0, 0, 0, 1}, Name: "CreateEmbeddings",
		Attributes: []*commonpb.KeyValue{
			kv("openinference.span.kind", "EMBEDDING"),
			kv("embedding.model_name", model),
			kv("embedding.invocation_parameters", `{"model": "`+request+`", "encoding_format": "base64"}`),
			kv("embedding.embeddings.0.embedding.text", "What is the capital of Italy?"),
			kv("embedding.embeddings.0.embedding.vector", vec),
			kv("llm.token_count.prompt", 9),
			kv("output.value", output),
			kv("output.mime_type", "application/json"),
		},
	}
}

func TestEmbeddingSpan(t *testing.T) {
	vec := make([]float64, 1024)
	for i := range vec {
		vec[i] = 0.0123
	}
	out := `{"data":[{"embedding":[` + strings.TrimSuffix(strings.Repeat("0.0123,", 1024), ",") +
		`],"index":0,"object":"embedding"}],"model":"text-embedding-3-small","usage":{"prompt_tokens":9,"total_tokens":9}}`

	sp := convertSpan(embeddingSpan("text-embedding-3-small", "openai/text-embedding-3-small", vec, out), "svc")
	if sp.Kind != model.KindEmbedding || sp.Model != "text-embedding-3-small" || sp.TokensIn != 9 {
		t.Fatalf("kind=%s model=%q tokens=%d", sp.Kind, sp.Model, sp.TokensIn)
	}
	if sp.Cost == nil || *sp.Cost != 9*0.02/1e6 {
		t.Errorf("cost: %v", sp.Cost)
	}
	a := sp.Payload.Attributes
	if _, ok := a["embedding.embeddings.0.embedding.vector"]; ok {
		t.Error("vector attribute kept")
	}
	if a["embedding.embeddings.0.embedding.text"] != "What is the capital of Italy?" {
		t.Error("text attribute dropped")
	}
	want := `{"data":[{"embedding":"[1024 floats]","index":0,"object":"embedding"}],"model":"text-embedding-3-small","usage":{"prompt_tokens":9,"total_tokens":9}}`
	if sp.Payload.Output != want {
		t.Errorf("output:\n got %s\nwant %s", sp.Payload.Output, want)
	}
}

func TestEmbeddingFreeModel(t *testing.T) {
	// OpenRouter reports the model without ":free"; the request has it.
	sp := convertSpan(embeddingSpan("nvidia/nemotron-3.5-embed-1b", "nvidia/nemotron-3.5-embed-1b:free", nil, ""), "svc")
	if sp.Model != "nvidia/nemotron-3.5-embed-1b:free" || sp.Cost == nil || *sp.Cost != 0 {
		t.Errorf("model=%q cost=%v", sp.Model, sp.Cost)
	}
	// A request to another model does not make the reported one free.
	sp = convertSpan(embeddingSpan("nvidia/nemotron-3.5-embed-1b", "other/model:free", nil, ""), "svc")
	if sp.Model != "nvidia/nemotron-3.5-embed-1b" || sp.Cost == nil || *sp.Cost != 9*0.015/1e6 {
		t.Errorf("model=%q cost=%v", sp.Model, sp.Cost)
	}
}

func TestShortenVectors(t *testing.T) {
	for in, want := range map[string]string{
		`{"data":[{"embedding":"` + strings.Repeat("A", 100) + `"}]}`: `{"data":[{"embedding":"[base64, 100 chars]"}]}`,
		`[[1,2,3,4,5,6,7,8]]`:         `["[8 floats]"]`,
		`{"scores":[1,2,3],"x":1.50}`: `{"scores":[1,2,3],"x":1.50}`, // short list, as is
		`not json`:                    `not json`,
		`{"embedding":"short"}`:       `{"embedding":"short"}`,
	} {
		if got := shortenVectors(in); got != want {
			t.Errorf("shortenVectors(%.40s) = %s, want %s", in, got, want)
		}
	}
}
