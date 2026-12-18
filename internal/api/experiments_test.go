package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dyeto/symod/internal/store"
)

// itemTrace builds an OTLP JSON request with a root span (the item) and an
// LLM child. attrs are extra root attributes, e.g. the experiment ones.
func itemTrace(traceID, service string, start time.Time, dur time.Duration, status int, input, output, attrs string) []byte {
	ns := start.UnixNano()
	return []byte(fmt.Sprintf(`{"resourceSpans":[{"resource":{"attributes":[
		{"key":"service.name","value":{"stringValue":%q}}]},
		"scopeSpans":[{"spans":[
		{"traceId":%q,"spanId":"00000000000000a1","name":"item",
		 "startTimeUnixNano":"%d","endTimeUnixNano":"%d","status":{"code":%d},
		 "attributes":[{"key":"input.value","value":{"stringValue":%q}},
		  {"key":"output.value","value":{"stringValue":%q}}%s]},
		{"traceId":%q,"spanId":"00000000000000a2","parentSpanId":"00000000000000a1","name":"llm",
		 "startTimeUnixNano":"%d","endTimeUnixNano":"%d","status":{"code":1},
		 "attributes":[{"key":"openinference.span.kind","value":{"stringValue":"LLM"}},
		  {"key":"llm.cost.total","value":{"doubleValue":0.01}},
		  {"key":"llm.token_count.prompt","value":{"intValue":"100"}}]}]}]}]}`,
		service, traceID, ns, ns+int64(dur), status, input, output, attrs,
		traceID, ns, ns+int64(dur)/2))
}

func expAttrs(name, item string) string {
	s := fmt.Sprintf(`,{"key":"symod.experiment.name","value":{"stringValue":%q}}`, name)
	if item != "" {
		s += fmt.Sprintf(`,{"key":"symod.experiment.item.id","value":{"stringValue":%q}}`, item)
	}
	return s
}

func tid(n int) string { return fmt.Sprintf("%032x", n) }

func TestExperimentIngest(t *testing.T) {
	e := setup(t)
	now := time.Now()
	long := strings.Repeat("é", 250)
	// Trimmed, cut to 200 characters, a numeric item ID.
	e.post(t, itemTrace(tid(1), "app", now, time.Second, 1, "q", "a",
		`,{"key":"symod.experiment.name","value":{"stringValue":"  `+long+`  "}},
		  {"key":"symod.experiment.item.id","value":{"intValue":"42"}}`))
	// Set only on the inner span: still on the trace.
	inner := strings.Replace(string(itemTrace(tid(2), "app", now, time.Second, 1, "q", "a", "")),
		`{"key":"openinference.span.kind"`, `{"key":"symod.experiment.name","value":{"stringValue":"exp-inner"}},
		{"key":"symod.experiment.item.id","value":{"stringValue":"i1"}},{"key":"openinference.span.kind"`, 1)
	e.post(t, []byte(inner))
	e.post(t, itemTrace(tid(3), "app", now, time.Second, 1, "q", "a", ""))
	e.writer.Flush()

	var tr struct{ Trace store.TraceSummary }
	e.get(t, "/api/traces/"+tid(1), 200, &tr)
	if tr.Trace.Experiment != strings.Repeat("é", 200) || tr.Trace.Item != "42" {
		t.Errorf("cut experiment: %d chars, item %q", len([]rune(tr.Trace.Experiment)), tr.Trace.Item)
	}
	e.get(t, "/api/traces/"+tid(2), 200, &tr)
	if tr.Trace.Experiment != "exp-inner" || tr.Trace.Item != "i1" {
		t.Errorf("inner span: %q %q", tr.Trace.Experiment, tr.Trace.Item)
	}
	tr.Trace = store.TraceSummary{} // omitted fields keep their old value when decoding
	e.get(t, "/api/traces/"+tid(3), 200, &tr)
	if tr.Trace.Experiment != "" || tr.Trace.Item != "" {
		t.Errorf("no attributes: %q %q", tr.Trace.Experiment, tr.Trace.Item)
	}
}

func TestExperiments(t *testing.T) {
	e := setup(t)
	t0 := time.Now().Add(-2 * time.Hour)
	// Experiment A (older): q1 failed then retried, q2, q3 only in A, one trace without an item.
	e.post(t, itemTrace(tid(1), "app", t0, 1*time.Second, 2, "Q1", "boom", expAttrs("exp/a", "q1")))
	e.post(t, itemTrace(tid(2), "app", t0.Add(time.Minute), 2*time.Second, 1, "Q1", "A1", expAttrs("exp/a", "q1")))
	e.post(t, itemTrace(tid(3), "app", t0.Add(2*time.Minute), 3*time.Second, 1, "Q2", "A2", expAttrs("exp/a", "q2")))
	e.post(t, itemTrace(tid(4), "app", t0.Add(3*time.Minute), 4*time.Second, 1, "Q3", "A3", expAttrs("exp/a", "q3")))
	e.post(t, itemTrace(tid(5), "app", t0.Add(4*time.Minute), 5*time.Second, 1, "setup", "", expAttrs("exp/a", "")))
	// Experiment B (newer): q1, q2, q4 only in B, other project.
	t1 := t0.Add(time.Hour)
	e.post(t, itemTrace(tid(11), "app", t1, time.Second, 1, "Q1", "B1", expAttrs("exp-b", "q1")))
	e.post(t, itemTrace(tid(12), "app", t1.Add(time.Minute), time.Second, 1, "Q2", "B2", expAttrs("exp-b", "q2")))
	e.post(t, itemTrace(tid(13), "app", t1.Add(2*time.Minute), time.Second, 1, "Q4", "B4", expAttrs("exp-b", "q4")))
	e.post(t, itemTrace(tid(20), "other", t1, time.Second, 1, "x", "y", expAttrs("exp-c", "z")))
	e.writer.Flush()

	e.mustSend(t, `{"scores":[
		{"trace_id":"`+tid(1)+`","name":"correct","value":0},
		{"trace_id":"`+tid(2)+`","name":"correct","value":4,"label":"pass"},
		{"trace_id":"`+tid(3)+`","name":"correct","value":2,"label":"fail"},
		{"trace_id":"`+tid(4)+`","name":"correct","value":5,"label":"pass"},
		{"trace_id":"`+tid(2)+`","name":"latency_ok","value":true},
		{"trace_id":"`+tid(3)+`","name":"latency_ok","value":true},
		{"trace_id":"`+tid(11)+`","name":"correct","value":3},
		{"trace_id":"`+tid(12)+`","name":"correct","value":5},
		{"trace_id":"`+tid(11)+`","name":"latency_ok","value":true},
		{"trace_id":"`+tid(12)+`","name":"latency_ok","value":false},
		{"trace_id":"`+tid(3)+`","span_id":"00000000000000a2","name":"span_only","value":1},
		{"experiment":"exp/a","name":"f1","value":0.8,"explanation":"from code"}]}`)

	var list struct {
		Experiments []store.ExperimentSummary
		NextCursor  string `json:"next_cursor"`
	}
	e.get(t, "/api/experiments", 200, &list)
	if len(list.Experiments) != 3 || list.Experiments[0].Name != "exp-c" && list.Experiments[0].Name != "exp-b" {
		t.Fatalf("list: %+v", list.Experiments)
	}
	e.get(t, "/api/experiments?service=app&limit=1", 200, &list)
	if len(list.Experiments) != 1 || list.Experiments[0].Name != "exp-b" || list.NextCursor == "" {
		t.Fatalf("page 1: %+v %q", list.Experiments, list.NextCursor)
	}
	e.get(t, "/api/experiments?service=app&limit=1&cursor="+url.QueryEscape(list.NextCursor), 200, &list)
	if len(list.Experiments) != 1 || list.Experiments[0].Name != "exp/a" || list.NextCursor != "" {
		t.Fatalf("page 2: %+v %q", list.Experiments, list.NextCursor)
	}
	a := list.Experiments[0]
	// Retries count in traces, errors and cost; items count once.
	if a.Traces != 5 || a.Items != 3 || a.Errors != 1 || !near(a.Cost, 0.05) || a.TokensIn != 500 {
		t.Errorf("totals: %+v", a)
	}
	if a.P50Ns != int64(3*time.Second) || a.P95Ns != int64(5*time.Second) {
		t.Errorf("durations: %d %d", a.P50Ns, a.P95Ns)
	}
	if len(a.Scores) != 1 || a.Scores[0].Name != "f1" || a.Scores[0].Explanation != "from code" {
		t.Errorf("experiment scores: %+v", a.Scores)
	}
	// Latest trace per item: q1 is 4 (not 0), so correct = (4+2+5)/3; span scores left out.
	if len(a.ItemScores) != 2 {
		t.Fatalf("item scores: %+v", a.ItemScores)
	}
	c := a.ItemScores[0]
	if c.Name != "correct" || c.Count != 3 || c.Values != 3 || c.Avg == nil || !near(*c.Avg, 11.0/3) ||
		len(c.Labels) != 2 || c.Labels[0] != (store.LabelCount{Label: "pass", Count: 2}) {
		t.Errorf("correct: %+v", c)
	}
	if l := a.ItemScores[1]; l.Name != "latency_ok" || !l.IsBool || l.Avg == nil || *l.Avg != 1 {
		t.Errorf("latency_ok: %+v", l)
	}

	// One experiment; its name holds a slash.
	var d store.ExperimentDetail
	e.get(t, "/api/experiments/"+url.PathEscape("exp/a"), 200, &d)
	if len(d.Items) != 3 || d.UnassignedCount != 1 || len(d.Unassigned) != 1 || d.Unassigned[0].TraceID != tid(5) {
		t.Fatalf("detail: %d items, unassigned %d", len(d.Items), d.UnassignedCount)
	}
	q1 := d.Items[0]
	if q1.Item != "q1" || q1.Trace.TraceID != tid(2) || q1.Runs != 2 || q1.Input != "Q1" || q1.Output != "A1" ||
		len(q1.Scores) != 2 {
		t.Errorf("q1: %+v", q1)
	}
	if len(d.Items[1].Scores) != 2 { // span_only is on a span: not an item score
		t.Errorf("q2 scores: %+v", d.Items[1].Scores)
	}
	e.get(t, "/api/experiments/nope", 404, nil)

	// The trace list by experiment and item.
	var traces struct{ Traces []store.TraceSummary }
	e.get(t, "/api/traces?experiment="+url.QueryEscape("exp/a"), 200, &traces)
	if len(traces.Traces) != 5 {
		t.Errorf("experiment filter: %d", len(traces.Traces))
	}
	e.get(t, "/api/traces?experiment="+url.QueryEscape("exp/a")+"&item=q1", 200, &traces)
	if len(traces.Traces) != 2 {
		t.Errorf("item filter: %d", len(traces.Traces))
	}

	// Compare: correct q1 4→3 worse, q2 2→5 better; latency_ok q1 same, q2 worse.
	e.put(t, "/api/scores/latency_ok/direction", `{"direction":"higher"}`)
	var cmp store.ExperimentComparison
	e.get(t, "/api/experiments/compare?a="+url.QueryEscape("exp/a")+"&b=exp-b", 200, &cmp)
	if cmp.A.Name != "exp/a" || cmp.B.Name != "exp-b" || len(cmp.Items) != 2 ||
		len(cmp.OnlyA) != 1 || cmp.OnlyA[0].Item != "q3" || len(cmp.OnlyB) != 1 || cmp.OnlyB[0].Item != "q4" {
		t.Fatalf("compare: %+v", cmp)
	}
	want := []store.ScoreChange{
		{Name: "correct", Direction: "higher", Better: 1, Worse: 1},
		{Name: "latency_ok", Direction: "higher", Same: 1, Worse: 1},
	}
	if fmt.Sprint(cmp.Changes) != fmt.Sprint(want) {
		t.Errorf("changes: %+v", cmp.Changes)
	}
	e.put(t, "/api/scores/correct/direction", `{"direction":"lower"}`)
	e.get(t, "/api/experiments/compare?a="+url.QueryEscape("exp/a")+"&b=exp-b", 200, &cmp)
	if cmp.Changes[0].Better != 1 || cmp.Changes[0].Worse != 1 || cmp.Changes[0].Direction != "lower" {
		t.Errorf("lower: %+v", cmp.Changes[0])
	}
	e.put(t, "/api/scores/correct/direction", `{"direction":"none"}`)
	e.get(t, "/api/experiments/compare?a="+url.QueryEscape("exp/a")+"&b=exp-b", 200, &cmp)
	if c := cmp.Changes[0]; c.Changed != 2 || c.Better+c.Worse != 0 {
		t.Errorf("none: %+v", c)
	}
	e.get(t, "/api/experiments/compare?a=exp-b", 400, nil)
	e.get(t, "/api/experiments/compare?a=exp-b&b=nope", 404, nil)
}

func (e *env) put(t *testing.T, path, body string) {
	t.Helper()
	req, _ := http.NewRequest("PUT", e.srv.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("PUT %s: %d", path, resp.StatusCode)
	}
}
