package api

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/dyeto/symod/internal/model"
	"github.com/dyeto/symod/internal/store"
)

// llmTrace builds an OTLP JSON request with one LLM span.
func llmTrace(traceID, service, modelName string, start time.Time, in, out int, status int, extra string) []byte {
	ns := start.UnixNano()
	return []byte(fmt.Sprintf(`{"resourceSpans":[{"resource":{"attributes":[
		{"key":"service.name","value":{"stringValue":%q}}]},
		"scopeSpans":[{"spans":[{"traceId":%q,"spanId":"00f067aa0ba902b7","name":"llm",
		"startTimeUnixNano":"%d","endTimeUnixNano":"%d","status":{"code":%d},
		"attributes":[
			{"key":"openinference.span.kind","value":{"stringValue":"LLM"}},
			{"key":"llm.model_name","value":{"stringValue":%q}},
			{"key":"llm.token_count.prompt","value":{"intValue":"%d"}},
			{"key":"llm.token_count.completion","value":{"intValue":"%d"}}%s]}]}]}]}`,
		service, traceID, ns, ns+int64(time.Second), status, modelName, in, out, extra))
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestCostAtIngest(t *testing.T) {
	e := setup(t)
	e.post(t, readFixture(t, "agent_run.json"))
	e.writer.Flush()

	var got struct {
		Trace store.TraceSummary
		Spans []model.Span
	}
	e.get(t, "/api/traces/4bf92f3577b34da6a3ce929d0e0e4736", 200, &got)
	sum := 0.0
	for _, sp := range got.Spans {
		if sp.TokensIn+sp.TokensOut == 0 {
			if sp.Cost != nil {
				t.Errorf("span %s without tokens has cost %v", sp.Name, *sp.Cost)
			}
			continue
		}
		if sp.Cost == nil {
			t.Fatalf("span %s (%s) has no cost", sp.Name, sp.Model)
		}
		sum += *sp.Cost
		if sp.TokensIn == 412 && !near(*sp.Cost, (412*3+61*15)/1e6) {
			t.Errorf("first LLM cost %v", *sp.Cost)
		}
	}
	if sum == 0 || !near(got.Trace.Cost, sum) || got.Trace.Unpriced != 0 {
		t.Fatalf("trace cost %v unpriced %d, spans sum %v", got.Trace.Cost, got.Trace.Unpriced, sum)
	}

	// A cost reported by the instrumentation wins over the price table.
	e.post(t, llmTrace(strings.Repeat("a", 32), "svc", "claude-sonnet-4-5", time.Now(), 1000, 1000, 1,
		`,{"key":"llm.cost.total","value":{"doubleValue":0.5}}`))
	e.writer.Flush()
	e.get(t, "/api/traces/"+strings.Repeat("a", 32), 200, &got)
	if got.Trace.Cost != 0.5 {
		t.Fatalf("reported cost not used: %v", got.Trace.Cost)
	}
}

func TestStats(t *testing.T) {
	e := setup(t)
	now := time.Now()
	e.post(t, llmTrace(strings.Repeat("1", 32), "app-a", "claude-sonnet-4-5", now.Add(-time.Hour), 1_000_000, 0, 1, ""))
	e.post(t, llmTrace(strings.Repeat("2", 32), "app-b", "my-local-llm", now.Add(-2*time.Hour), 500, 100, 2, ""))
	e.post(t, llmTrace(strings.Repeat("3", 32), "app-a", "claude-sonnet-4-5", now.Add(-30*time.Hour), 10, 10, 1, ""))
	e.writer.Flush()

	var s struct {
		Range    string
		BucketNs int64 `json:"bucket_ns"`
		store.Stats
	}
	e.get(t, "/api/stats?range=24h&tz=60", 200, &s)
	tot := s.Totals
	if tot.Traces != 2 || tot.Errors != 1 || tot.LLMCalls != 2 || tot.TokensIn != 1_000_500 || tot.TokensOut != 100 {
		t.Fatalf("totals %+v", tot)
	}
	if !near(tot.Cost, 3) || tot.Unpriced != 1 {
		t.Fatalf("cost %v unpriced %d", tot.Cost, tot.Unpriced)
	}
	if tot.P50Ns != int64(time.Second) || tot.P95Ns != int64(time.Second) {
		t.Fatalf("latency %d %d", tot.P50Ns, tot.P95Ns)
	}
	if s.Previous.Traces != 1 {
		t.Fatalf("previous window traces %d", s.Previous.Traces)
	}
	if len(s.Series) != 24 || s.BucketNs != int64(time.Hour) {
		t.Fatalf("series len %d bucket %d", len(s.Series), s.BucketNs)
	}
	var traces, in int64
	for _, b := range s.Series {
		traces += b.Traces
		in += b.TokensIn
	}
	if traces != 2 || in != 1_000_500 {
		t.Fatalf("series sums: traces %d tokens %d", traces, in)
	}
	if len(s.Models) != 2 || s.Models[0].Model != "claude-sonnet-4-5" || s.Models[1].Unpriced != 1 {
		t.Fatalf("models %+v", s.Models)
	}
	if len(s.Services) != 2 || s.Services[0].Service != "app-a" {
		t.Fatalf("services %+v", s.Services)
	}
	if len(s.TopTraces) != 1 || !near(s.TopTraces[0].Cost, 3) {
		t.Fatalf("top traces %+v", s.TopTraces)
	}

	e.get(t, "/api/stats?range=7d&service=app-b", 200, &s)
	if s.Totals.Traces != 1 || len(s.Series) != 7 {
		t.Fatalf("7d app-b: %+v, %d buckets", s.Totals, len(s.Series))
	}
	e.get(t, "/api/stats?range=1y", 400, nil)
	e.get(t, "/api/stats?tz=abc", 400, nil)

	// A price added later (SYMOD_PRICES + restart) fills stored spans.
	n, err := e.store.Reprice(context.Background(), func(m string, in, out, cr, cw int64) (float64, bool) {
		return 0.25, m == "my-local-llm"
	})
	if err != nil || n != 1 {
		t.Fatalf("reprice: %d %v", n, err)
	}
	e.get(t, "/api/stats?range=24h", 200, &s)
	if !near(s.Totals.Cost, 3.25) || s.Totals.Unpriced != 0 {
		t.Fatalf("after reprice: cost %v unpriced %d", s.Totals.Cost, s.Totals.Unpriced)
	}
}

type toolCall struct {
	name   string
	ms     int
	failed bool
}

// toolTrace builds an OTLP JSON request with one tool span per call.
func toolTrace(traceID string, start time.Time, calls ...toolCall) []byte {
	var spans []string
	for i, c := range calls {
		ns := start.UnixNano() + int64(i)*int64(time.Second)
		code := 1
		if c.failed {
			code = 2
		}
		spans = append(spans, fmt.Sprintf(`{"traceId":%q,"spanId":"%016x","name":%q,
			"startTimeUnixNano":"%d","endTimeUnixNano":"%d","status":{"code":%d},
			"attributes":[{"key":"openinference.span.kind","value":{"stringValue":"TOOL"}},
				{"key":"tool.name","value":{"stringValue":%q}}]}`,
			traceID, i+1, c.name, ns, ns+int64(c.ms)*int64(time.Millisecond), code, c.name))
	}
	return []byte(`{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"svc"}}]},
		"scopeSpans":[{"spans":[` + strings.Join(spans, ",") + `]}]}]}`)
}

func TestToolStats(t *testing.T) {
	e := setup(t)
	now := time.Now().Add(-time.Hour)
	var calls []toolCall
	for ms := 1; ms <= 100; ms++ {
		calls = append(calls, toolCall{"search", ms, ms == 100})
	}
	e.post(t, toolTrace(strings.Repeat("1", 32), now, calls...))
	e.post(t, toolTrace(strings.Repeat("2", 32), now, toolCall{"search", 10, false}, toolCall{"book", 30, true}, toolCall{"book", 10, false}))
	e.post(t, toolTrace(strings.Repeat("3", 32), now.Add(-48*time.Hour), toolCall{"old", 10, false}))
	e.writer.Flush()

	var s store.Stats
	e.get(t, "/api/stats?range=24h", 200, &s)
	if len(s.Tools) != 2 {
		t.Fatalf("tools %+v", s.Tools)
	}
	search, book := s.Tools[0], s.Tools[1]
	ms := int64(time.Millisecond)
	// 101 calls: the p95 is the 96th fastest (nearest rank), 95 ms.
	if search.Name != "search" || search.Calls != 101 || search.Errors != 1 || search.Traces != 2 || search.FailedTraces != 1 || search.P95Ns != 95*ms {
		t.Fatalf("search %+v", search)
	}
	if search.AvgNs != (5050+10)*ms/101 {
		t.Fatalf("search avg %d", search.AvgNs)
	}
	if book.Name != "book" || book.Calls != 2 || book.Errors != 1 || book.AvgNs != 20*ms || book.P95Ns != 30*ms {
		t.Fatalf("book %+v", book)
	}

	var list struct{ Traces []store.TraceSummary }
	e.get(t, "/api/traces?tool=search", 200, &list)
	if len(list.Traces) != 2 {
		t.Fatalf("tool=search: %d traces", len(list.Traces))
	}
	e.get(t, "/api/traces?tool=book&tool_failed=1", 200, &list)
	if len(list.Traces) != 1 || list.Traces[0].TraceID != strings.Repeat("2", 32) {
		t.Fatalf("tool=book failed: %+v", list.Traces)
	}
	e.get(t, "/api/traces?tool=search&tool_failed=1", 200, &list)
	if len(list.Traces) != 1 || list.Traces[0].TraceID != strings.Repeat("1", 32) {
		t.Fatalf("tool=search failed: %+v", list.Traces)
	}
}
