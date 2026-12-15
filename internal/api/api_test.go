package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyeto/symod/internal/ingest"
	"github.com/dyeto/symod/internal/model"
	"github.com/dyeto/symod/internal/store"
)

type env struct {
	srv    *httptest.Server
	writer *store.Writer
	store  *store.Store
}

func setup(t *testing.T) *env {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(filepath.Join(t.TempDir(), "data", "symod.db"))
	if err != nil {
		t.Fatal(err)
	}
	w := store.NewWriter(st, log, time.Hour, 1_000_000) // flush only on demand
	mux := http.NewServeMux()
	mux.Handle("POST /v1/traces", ingest.Handler(w, log))
	Register(mux, st, log)
	srv := httptest.NewServer(mux)
	t.Cleanup(func() { srv.Close(); w.Close(); st.Close() })
	return &env{srv, w, st}
}

func (e *env) post(t *testing.T, body []byte) {
	t.Helper()
	resp, err := http.Post(e.srv.URL+"/v1/traces", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("ingest status %d", resp.StatusCode)
	}
}

func (e *env) get(t *testing.T, path string, want int, v any) {
	t.Helper()
	resp, err := http.Get(e.srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != want {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("GET %s: status %d, want %d: %s", path, resp.StatusCode, want, b)
	}
	if v != nil {
		if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
			t.Fatal(err)
		}
	}
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../../testdata/otlp/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type listResp struct {
	Traces     []store.TraceSummary `json:"traces"`
	NextCursor string               `json:"next_cursor"`
}

type traceResp struct {
	Trace store.TraceSummary `json:"trace"`
	Spans []model.Span       `json:"spans"`
}

func TestEndToEnd(t *testing.T) {
	e := setup(t)
	for _, f := range []string{"agent_run.json", "error_run.json", "unknown_attrs.json"} {
		e.post(t, readFixture(t, f))
	}
	e.writer.Flush()

	var list listResp
	e.get(t, "/api/traces", 200, &list)
	if len(list.Traces) != 3 || list.NextCursor != "" {
		t.Fatalf("got %d traces, cursor %q", len(list.Traces), list.NextCursor)
	}

	var agent traceResp
	e.get(t, "/api/traces/4bf92f3577b34da6a3ce929d0e0e4736", 200, &agent)
	tr := agent.Trace
	if tr.Name != "AgentExecutor" || tr.RootKind != model.KindAgent || tr.Service != "travel-agent" {
		t.Errorf("trace: %+v", tr)
	}
	if tr.SpanCount != 6 || tr.LLMCount != 2 || tr.ToolCount != 2 || tr.TokensIn != 412+655 || tr.TokensOut != 61+58 {
		t.Errorf("trace counts: %+v", tr)
	}
	if tr.Status != model.StatusOK || tr.Model != "claude-sonnet-4-5" || tr.SessionID != "sess-paris-01" {
		t.Errorf("trace status/model/session: %+v", tr)
	}
	if tr.EndNs-tr.StartNs != 4200*int64(time.Millisecond) {
		t.Errorf("duration = %d", tr.EndNs-tr.StartNs)
	}
	if len(agent.Spans) != 6 || agent.Spans[0].Name != "AgentExecutor" || len(agent.Spans[1].Payload.MessagesIn) != 2 {
		t.Errorf("spans not ordered or payload missing: %+v", agent.Spans[0])
	}

	var errList listResp
	e.get(t, "/api/traces?status=error", 200, &errList)
	if len(errList.Traces) != 1 || errList.Traces[0].Status != model.StatusError {
		t.Errorf("error filter: %+v", errList.Traces)
	}

	var svc listResp
	e.get(t, "/api/traces?service=legacy-search", 200, &svc)
	if len(svc.Traces) != 1 || svc.Traces[0].Name != "GET /api/search" || svc.Traces[0].RootKind != model.KindSpan {
		t.Errorf("service filter: %+v", svc.Traces)
	}

	var services struct {
		Services []store.Service `json:"services"`
	}
	e.get(t, "/api/services", 200, &services)
	if len(services.Services) != 2 || services.Services[0].Name != "travel-agent" || services.Services[0].Traces != 2 {
		t.Errorf("services: %+v", services.Services)
	}

	e.get(t, "/api/traces/doesnotexist", 404, nil)
	e.get(t, "/api/traces?cursor=garbage", 400, nil)
}

// Spans of one trace may arrive in several requests and in any order.
func TestOutOfOrderSpans(t *testing.T) {
	e := setup(t)
	var doc map[string]any
	json.Unmarshal(readFixture(t, "agent_run.json"), &doc)
	scope := doc["resourceSpans"].([]any)[0].(map[string]any)["scopeSpans"].([]any)[0].(map[string]any)
	spans := scope["spans"].([]any)

	// Children first (one request each, last to first), the root last.
	for i := len(spans) - 1; i >= 0; i-- {
		scope["spans"] = []any{spans[i]}
		b, _ := json.Marshal(doc)
		e.post(t, b)
		e.writer.Flush()
		if i == 3 {
			var mid traceResp
			e.get(t, "/api/traces/4bf92f3577b34da6a3ce929d0e0e4736", 200, &mid)
			if mid.Trace.SpanCount != 3 || mid.Trace.Name == "AgentExecutor" {
				t.Errorf("partial trace: %+v", mid.Trace)
			}
		}
	}
	var tr traceResp
	e.get(t, "/api/traces/4bf92f3577b34da6a3ce929d0e0e4736", 200, &tr)
	if tr.Trace.Name != "AgentExecutor" || tr.Trace.SpanCount != 6 || tr.Trace.TokensIn != 412+655 {
		t.Errorf("final trace: %+v", tr.Trace)
	}

	// Re-sending the same spans must not duplicate them.
	scope["spans"] = spans
	b, _ := json.Marshal(doc)
	e.post(t, b)
	e.writer.Flush()
	e.get(t, "/api/traces/4bf92f3577b34da6a3ce929d0e0e4736", 200, &tr)
	if tr.Trace.SpanCount != 6 {
		t.Errorf("duplicates after resend: %d spans", tr.Trace.SpanCount)
	}
}

func TestPagination(t *testing.T) {
	e := setup(t)
	var doc map[string]any
	json.Unmarshal(readFixture(t, "unknown_attrs.json"), &doc)
	scope := doc["resourceSpans"].([]any)[0].(map[string]any)["scopeSpans"].([]any)[0].(map[string]any)
	root := scope["spans"].([]any)[0].(map[string]any)
	for i := 0; i < 7; i++ {
		root["traceId"] = fmt.Sprintf("%032x", i+1)
		root["startTimeUnixNano"] = fmt.Sprint(1765800000000000000 + i%3) // ties on start time
		scope["spans"] = []any{root}
		b, _ := json.Marshal(doc)
		e.post(t, b)
	}
	e.writer.Flush()

	seen := map[string]bool{}
	cursor := ""
	for page := 0; page < 10; page++ {
		var list listResp
		e.get(t, "/api/traces?limit=3&cursor="+cursor, 200, &list)
		for _, tr := range list.Traces {
			if seen[tr.TraceID] {
				t.Fatalf("trace %s on two pages", tr.TraceID)
			}
			seen[tr.TraceID] = true
		}
		if list.NextCursor == "" {
			break
		}
		cursor = list.NextCursor
	}
	if len(seen) != 7 {
		t.Errorf("paged through %d traces, want 7", len(seen))
	}
}
