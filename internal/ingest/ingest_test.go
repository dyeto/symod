package ingest

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/dyeto/symod/internal/model"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../../testdata/otlp/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func convertFixture(t *testing.T, name string) map[string]model.Span {
	t.Helper()
	req, err := Decode(fixture(t, name), EncodingJSON)
	if err != nil {
		t.Fatal(err)
	}
	bySpan := map[string]model.Span{}
	for _, sp := range Convert(req) {
		bySpan[sp.Name+"/"+sp.SpanID[len(sp.SpanID)-2:]] = sp
	}
	return bySpan
}

func TestAgentRun(t *testing.T) {
	spans := convertFixture(t, "agent_run.json")
	if len(spans) != 6 {
		t.Fatalf("got %d spans, want 6", len(spans))
	}
	agent := spans["AgentExecutor/a1"]
	if agent.Kind != model.KindAgent || agent.ParentID != "" || agent.Service != "travel-agent" {
		t.Errorf("agent span: %+v", agent)
	}
	if agent.TraceID != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Errorf("trace id = %q (hex ids not decoded?)", agent.TraceID)
	}
	if agent.SessionID != "sess-paris-01" || agent.Status != model.StatusOK {
		t.Errorf("agent session/status: %q %q", agent.SessionID, agent.Status)
	}

	llm := spans["ChatAnthropic/a2"]
	if llm.Kind != model.KindLLM || llm.Model != "claude-sonnet-4-5" || llm.TokensIn != 412 || llm.TokensOut != 61 {
		t.Errorf("llm span: kind=%s model=%s tokens=%d/%d", llm.Kind, llm.Model, llm.TokensIn, llm.TokensOut)
	}
	if llm.ParentID != agent.SpanID {
		t.Errorf("llm parent = %q, want %q", llm.ParentID, agent.SpanID)
	}
	in, out := llm.Payload.MessagesIn, llm.Payload.MessagesOut
	if len(in) != 2 || in[0].Role != "system" || in[1].Role != "user" {
		t.Fatalf("input messages: %+v", in)
	}
	if len(out) != 1 || len(out[0].ToolCalls) != 2 {
		t.Fatalf("output messages: %+v", out)
	}
	if tc := out[0].ToolCalls[0]; tc.Name != "get_weather" || tc.ID != "call_w1" || !strings.Contains(tc.Arguments, "Paris") {
		t.Errorf("tool call: %+v", tc)
	}
	for k := range llm.Payload.Attributes {
		if strings.HasPrefix(k, "llm.input_messages") || strings.HasPrefix(k, "llm.output_messages") {
			t.Errorf("message attribute %q kept in attributes (stored twice)", k)
		}
	}
	if _, ok := llm.Payload.Attributes["llm.invocation_parameters"]; !ok {
		t.Error("other attributes should be kept")
	}

	llm2 := spans["ChatAnthropic/a6"]
	if m := llm2.Payload.MessagesIn; len(m) != 5 || m[3].Role != "tool" || m[3].ToolCallID != "call_w1" {
		t.Errorf("tool result messages: %+v", m)
	}

	tool := spans["get_weather/a3"]
	if tool.Kind != model.KindTool || tool.Payload.Tool == nil || tool.Payload.Tool.Name != "get_weather" {
		t.Errorf("tool span: %+v", tool)
	}
	if tool.Payload.InputMime != "application/json" || !strings.Contains(tool.Payload.Output, "light rain") {
		t.Errorf("tool payload: %+v", tool.Payload)
	}

	ret := spans["hotel_index/a5"]
	if ret.Kind != model.KindRetriever || len(ret.Payload.Documents) != 2 || ret.Payload.Documents[0].Score != 0.91 {
		t.Errorf("retriever: %+v", ret.Payload.Documents)
	}
}

func TestErrorRun(t *testing.T) {
	spans := convertFixture(t, "error_run.json")
	tool := spans["book_hotel/b3"]
	if tool.Status != model.StatusError || tool.StatusMessage != "PaymentGatewayError: card declined" {
		t.Errorf("tool status: %q %q", tool.Status, tool.StatusMessage)
	}
	if len(tool.Payload.Events) != 1 || tool.Payload.Events[0].Name != "exception" {
		t.Errorf("events: %+v", tool.Payload.Events)
	}
	llm := spans["ChatAnthropic/b2"]
	if out := llm.Payload.MessagesOut; len(out) != 1 || out[0].Content != "" || len(out[0].ToolCalls) != 1 {
		t.Errorf("tool-call-only message: %+v", out)
	}
}

func TestUnknownAttributes(t *testing.T) {
	spans := convertFixture(t, "unknown_attrs.json")
	sp := spans["SELECT products/c2"]
	if sp.Kind != model.KindSpan || sp.Service != "legacy-search" {
		t.Errorf("generic span: kind=%s service=%s", sp.Kind, sp.Service)
	}
	a := sp.Payload.Attributes
	if a["db.system"] != "postgresql" || a["custom.cached"] != false {
		t.Errorf("attributes: %+v", a)
	}
	if tags, ok := a["custom.tags"].([]any); !ok || len(tags) != 2 {
		t.Errorf("array attribute: %#v", a["custom.tags"])
	}
	root := spans["GET /api/search/c1"]
	if root.Payload.Attributes["http.response.status_code"] != int64(200) {
		t.Errorf("int attribute: %#v", root.Payload.Attributes["http.response.status_code"])
	}
}

func TestTruncation(t *testing.T) {
	big := strings.Repeat("é", MaxFieldBytes) // 2 bytes per rune
	p := model.Payload{Input: big, Output: "small", MessagesIn: []model.Message{{Role: "user", Content: big}}}
	truncate(&p)
	if len(p.Input) > MaxFieldBytes || p.Truncated["input"] != 2*MaxFieldBytes {
		t.Errorf("input: len=%d truncated=%v", len(p.Input), p.Truncated)
	}
	if !strings.HasSuffix(p.Input, "é") {
		t.Error("cut inside a UTF-8 character")
	}
	if p.Output != "small" || p.Truncated["output"] != 0 {
		t.Error("small output must not be truncated")
	}
	if p.Truncated["messages_in"] == 0 {
		t.Error("message content not truncated")
	}
}

func TestProtobufMatchesJSON(t *testing.T) {
	req, err := Decode(fixture(t, "agent_run.json"), EncodingJSON)
	if err != nil {
		t.Fatal(err)
	}
	b, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	req2, err := Decode(b, EncodingProto)
	if err != nil {
		t.Fatal(err)
	}
	j1, _ := json.Marshal(Convert(req))
	j2, _ := json.Marshal(Convert(req2))
	if !bytes.Equal(j1, j2) {
		t.Error("protobuf and JSON decode differently")
	}
}

type memSink struct{ spans []model.Span }

func (m *memSink) Enqueue(s []model.Span) error { m.spans = append(m.spans, s...); return nil }

func TestHandler(t *testing.T) {
	sink := &memSink{}
	h := Handler(sink, slog.New(slog.NewTextHandler(io.Discard, nil)))
	post := func(body []byte, ct, ce string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(body))
		r.Header.Set("Content-Type", ct)
		if ce != "" {
			r.Header.Set("Content-Encoding", ce)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	if w := post(fixture(t, "agent_run.json"), "application/json", ""); w.Code != 200 || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("json: %d %s", w.Code, w.Body)
	}
	if len(sink.spans) != 6 {
		t.Errorf("sink got %d spans", len(sink.spans))
	}

	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write(fixture(t, "error_run.json"))
	zw.Close()
	if w := post(gz.Bytes(), "application/json", "gzip"); w.Code != 200 {
		t.Errorf("gzip: %d %s", w.Code, w.Body)
	}

	cases := []struct {
		name, ct, ce string
		body         []byte
		want         int
	}{
		{"bad json", "application/json", "", []byte("{nope"), 400},
		{"bad protobuf", "application/x-protobuf", "", []byte{0xff, 0xff, 0xff}, 400},
		{"unsupported type", "text/plain", "", []byte("hi"), 415},
		{"unsupported encoding", "application/json", "br", []byte("{}"), 415},
		{"too large", "application/json", "", make([]byte, MaxRequestBytes+1), 413},
	}
	for _, c := range cases {
		if w := post(c.body, c.ct, c.ce); w.Code != c.want {
			t.Errorf("%s: got %d, want %d", c.name, w.Code, c.want)
		}
	}
}
