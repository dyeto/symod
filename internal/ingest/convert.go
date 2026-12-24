package ingest

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"unicode/utf8"

	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/dyeto/symod/internal/model"
	"github.com/dyeto/symod/internal/pricing"
)

// MaxFieldBytes is the largest input, output or message content stored as is.
const MaxFieldBytes = 1 << 20

// Convert turns an OTLP export request into normalized spans.
// Spans without a valid trace or span ID are skipped.
func Convert(req *coltrace.ExportTraceServiceRequest) []model.Span {
	var out []model.Span
	for _, rs := range req.GetResourceSpans() {
		resAttrs := attrMap(rs.GetResource().GetAttributes())
		service, _ := resAttrs["service.name"].(string)
		if service == "" {
			service = "unknown_service"
		}
		for _, ss := range rs.GetScopeSpans() {
			for _, s := range ss.GetSpans() {
				if len(s.GetTraceId()) == 0 || len(s.GetSpanId()) == 0 {
					continue
				}
				out = append(out, convertSpan(s, service))
			}
		}
	}
	return out
}

func convertSpan(s *tracepb.Span, service string) model.Span {
	sp := model.Span{
		TraceID: hex.EncodeToString(s.GetTraceId()),
		SpanID:  hex.EncodeToString(s.GetSpanId()),
		Name:    s.GetName(),
		Kind:    model.KindSpan,
		Service: service,
		StartNs: int64(s.GetStartTimeUnixNano()),
		EndNs:   int64(s.GetEndTimeUnixNano()),
		Status:  model.StatusUnset,
	}
	if len(s.GetParentSpanId()) > 0 {
		sp.ParentID = hex.EncodeToString(s.GetParentSpanId())
	}
	if sp.EndNs < sp.StartNs {
		sp.EndNs = sp.StartNs
	}
	switch s.GetStatus().GetCode() {
	case tracepb.Status_STATUS_CODE_OK:
		sp.Status = model.StatusOK
	case tracepb.Status_STATUS_CODE_ERROR:
		sp.Status = model.StatusError
	}
	sp.StatusMessage = s.GetStatus().GetMessage()

	for _, e := range s.GetEvents() {
		ev := model.Event{Name: e.GetName(), TimeNs: int64(e.GetTimeUnixNano()), Attributes: attrMap(e.GetAttributes())}
		if e.GetName() == "exception" && sp.StatusMessage == "" {
			if msg, ok := ev.Attributes["exception.message"].(string); ok {
				sp.StatusMessage = msg
			}
		}
		sp.Payload.Events = append(sp.Payload.Events, ev)
	}

	attrs := attrMap(s.GetAttributes())
	applyOpenInference(&sp, attrs)
	// Kept in the attributes too, so the span panel shows them.
	sp.ExperimentID, sp.ExperimentName = experimentRun(attrs)
	if sp.ExperimentID != "" {
		sp.Item = experimentField(attrs["symod.experiment.item.id"])
	}
	if sp.Cost == nil && sp.TokensIn+sp.TokensOut > 0 {
		if c, ok := pricing.Cost(sp.Model, pricing.Usage{Input: sp.TokensIn, Output: sp.TokensOut,
			CacheRead: sp.CacheRead, CacheWrite: sp.CacheWrite}); ok {
			sp.Cost = &c
		}
	}
	if len(attrs) > 0 {
		sp.Payload.Attributes = attrs
	}
	truncate(&sp.Payload)
	return sp
}

// MaxExperimentField is the longest experiment ID, name or item ID kept, in characters.
const MaxExperimentField = 200

// ReservedExperimentID cannot be an experiment ID: /experiments/compare is
// the comparison page.
const ReservedExperimentID = "compare"

// experimentRun reads the experiment ID and name of a span. Without an ID,
// the name is the ID (one run per name, for plain OpenTelemetry); without a
// name, the ID is the name. The reserved ID leaves the span out of any run.
func experimentRun(attrs map[string]any) (id, name string) {
	id = experimentField(attrs["symod.experiment.id"])
	name = experimentField(attrs["symod.experiment.name"])
	if id == "" {
		id = name
	}
	if name == "" {
		name = id
	}
	if id == ReservedExperimentID {
		return "", ""
	}
	return id, name
}

// RefusedExperiment reports whether a span named an experiment with the
// reserved ID, so it was stored outside any run.
func RefusedExperiment(sp model.Span) bool {
	if sp.ExperimentID != "" {
		return false
	}
	id := experimentField(sp.Payload.Attributes["symod.experiment.id"])
	if id == "" {
		id = experimentField(sp.Payload.Attributes["symod.experiment.name"])
	}
	return id == ReservedExperimentID
}

// experimentField reads an experiment name or item ID: a string or a number,
// trimmed and cut to MaxExperimentField characters.
func experimentField(v any) string {
	s := strings.TrimSpace(str(v))
	if utf8.RuneCountInString(s) > MaxExperimentField {
		s = strings.TrimSpace(string([]rune(s)[:MaxExperimentField]))
	}
	return s
}

func truncate(p *model.Payload) {
	cut := func(field string, s *string) {
		if len(*s) > MaxFieldBytes {
			if p.Truncated == nil {
				p.Truncated = map[string]int{}
			}
			p.Truncated[field] = len(*s)
			*s = cutUTF8(*s, MaxFieldBytes)
		}
	}
	cut("input", &p.Input)
	cut("output", &p.Output)
	for i := range p.MessagesIn {
		cut("messages_in", &p.MessagesIn[i].Content)
	}
	for i := range p.MessagesOut {
		cut("messages_out", &p.MessagesOut[i].Content)
	}
	for i := range p.Documents {
		cut("documents", &p.Documents[i].Content)
	}
}

// cutUTF8 cuts s to at most n bytes without splitting a UTF-8 character.
func cutUTF8(s string, n int) string {
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}

func attrMap(kvs []*commonpb.KeyValue) map[string]any {
	m := make(map[string]any, len(kvs))
	for _, kv := range kvs {
		m[kv.GetKey()] = anyValue(kv.GetValue())
	}
	return m
}

func anyValue(v *commonpb.AnyValue) any {
	switch x := v.GetValue().(type) {
	case *commonpb.AnyValue_StringValue:
		return x.StringValue
	case *commonpb.AnyValue_BoolValue:
		return x.BoolValue
	case *commonpb.AnyValue_IntValue:
		return x.IntValue
	case *commonpb.AnyValue_DoubleValue:
		return x.DoubleValue
	case *commonpb.AnyValue_BytesValue:
		return base64.StdEncoding.EncodeToString(x.BytesValue)
	case *commonpb.AnyValue_ArrayValue:
		arr := make([]any, 0, len(x.ArrayValue.GetValues()))
		for _, e := range x.ArrayValue.GetValues() {
			arr = append(arr, anyValue(e))
		}
		return arr
	case *commonpb.AnyValue_KvlistValue:
		return attrMap(x.KvlistValue.GetValues())
	}
	return nil
}
