package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dyeto/symod/internal/store"
)

var (
	traceA = strings.Repeat("a", 32)
	traceB = strings.Repeat("b", 32)
)

// send sends a scores request and returns the status and the decoded body.
func (e *env) send(t *testing.T, method, body string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+"/v1/scores", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var out map[string]any
	json.Unmarshal(b, &out)
	return resp.StatusCode, out
}

func (e *env) mustSend(t *testing.T, body string) {
	t.Helper()
	if status, out := e.send(t, "POST", body); status != 200 {
		t.Fatalf("POST %s: %d %v", body, status, out)
	}
}

type scoredTrace struct {
	Scores []store.Score `json:"scores"`
}

func (e *env) scores(t *testing.T, traceID string) []store.Score {
	t.Helper()
	var got scoredTrace
	e.get(t, "/api/traces/"+traceID, 200, &got)
	return got.Scores
}

func TestPostScores(t *testing.T) {
	e := setup(t)
	e.post(t, llmTrace(traceA, "svc", "m", time.Now(), 1, 1, 1, ""))
	e.writer.Flush()

	// Each kind, on the trace and on a span; upper case IDs are accepted.
	e.mustSend(t, `{"trace_id":"`+strings.ToUpper(traceA)+`","name":"correctness","value":4,"explanation":"ok"}`)
	e.mustSend(t, `{"scores":[
		{"trace_id":"`+traceA+`","name":"has_sources","value":true,"source":"human"},
		{"trace_id":"`+traceA+`","name":"verdict","label":"pass"},
		{"trace_id":"`+traceA+`","span_id":"00f067aa0ba902b7","name":"faithfulness","value":0.2,"label":"fail","source":"llm"}]}`)
	got := e.scores(t, traceA)
	if len(got) != 4 {
		t.Fatalf("scores %+v", got)
	}
	byName := map[string]store.Score{}
	for _, s := range got {
		byName[s.Name] = s
	}
	if c := byName["correctness"]; c.Value != 4.0 || c.Scope != "trace" || c.Source != "code" || c.Explanation != "ok" {
		t.Errorf("correctness %+v", c)
	}
	if h := byName["has_sources"]; h.Value != true || h.Source != "human" {
		t.Errorf("has_sources %+v", h)
	}
	if v := byName["verdict"]; v.Value != nil || v.Label != "pass" {
		t.Errorf("verdict %+v", v)
	}
	if f := byName["faithfulness"]; f.Scope != "span" || f.SpanID != "00f067aa0ba902b7" || f.Value != 0.2 || f.Label != "fail" {
		t.Errorf("faithfulness %+v", f)
	}

	// Sending the same key again replaces the score and keeps created_at.
	created := byName["correctness"].CreatedAt
	time.Sleep(2 * time.Millisecond)
	e.mustSend(t, `{"trace_id":"`+traceA+`","name":"correctness","value":2}`)
	for _, s := range e.scores(t, traceA) {
		if s.Name == "correctness" && (s.Value != 2.0 || s.Explanation != "" || s.CreatedAt != created || s.UpdatedAt <= created) {
			t.Errorf("replaced %+v (created %d)", s, created)
		}
	}

	// A score before its trace: stored, and shown once the trace arrives.
	e.mustSend(t, `{"trace_id":"`+traceB+`","name":"correctness","value":5}`)
	e.get(t, "/api/traces/"+traceB, 404, nil)
	e.post(t, llmTrace(traceB, "svc", "m", time.Now(), 1, 1, 1, ""))
	e.writer.Flush()
	if got := e.scores(t, traceB); len(got) != 1 || got[0].Value != 5.0 {
		t.Fatalf("late trace scores %+v", got)
	}

	// Experiment and session targets.
	e.mustSend(t, `{"experiment_id":"prompt-v2","name":"f1","value":0.83}`)
	e.mustSend(t, `{"session_id":"conv-1","name":"resolved","value":true}`)
}

func TestScoreValidation(t *testing.T) {
	e := setup(t)
	e.post(t, llmTrace(traceA, "svc", "m", time.Now(), 1, 1, 1, ""))
	e.writer.Flush()
	tr := `"trace_id":"` + traceA + `"`
	cases := []struct{ body, want string }{
		{`{"name":"x","value":1}`, "exactly one target"},
		{`{` + tr + `,"experiment_id":"e","name":"x","value":1}`, "exactly one target"},
		{`{"trace_id":"abc","name":"x","value":1}`, "trace_id"},
		{`{"trace_id":"` + strings.Repeat("0", 32) + `","name":"x","value":1}`, "trace_id"},
		{`{` + tr + `,"span_id":"zz","name":"x","value":1}`, "span_id"},
		{`{"span_id":"00f067aa0ba902b7","experiment_id":"e","name":"x","value":1}`, "span_id needs trace_id"},
		{`{"experiment_id":"` + strings.Repeat("e", 201) + `","name":"x","value":1}`, "experiment"},
		{`{` + tr + `,"name":"","value":1}`, "name"},
		{`{` + tr + `,"name":"has space","value":1}`, "name"},
		{`{` + tr + `,"name":"` + strings.Repeat("n", 65) + `","value":1}`, "name"},
		{`{` + tr + `,"name":"x"}`, "value, a label"},
		{`{` + tr + `,"name":"x","value":"4"}`, "value"},
		{`{` + tr + `,"name":"x","value":1e400}`, "value"},
		{`{` + tr + `,"name":"x","value":[1]}`, "value"},
		{`{` + tr + `,"name":"x","label":""}`, "label"},
		{`{` + tr + `,"name":"x","label":"` + strings.Repeat("l", 101) + `"}`, "label"},
		{`{` + tr + `,"name":"x","value":1,"explanation":"` + strings.Repeat("e", 2001) + `"}`, "explanation"},
		{`{` + tr + `,"name":"x","value":1,"source":"bot"}`, "source"},
		{`{` + tr + `,"name":"x","value":1,"comment":"typo"}`, `unknown field "comment"`},
		{`[1]`, "JSON object"},
		{`{"scores":[]}`, "1 to 1000"},
	}
	for _, c := range cases {
		status, out := e.send(t, "POST", c.body)
		if msg, _ := out["error"].(string); status != 400 || !strings.Contains(msg, c.want) {
			t.Errorf("%s: %d %v, want 400 with %q", c.body, status, out, c.want)
		}
	}

	// One bad score refuses the whole batch, and says which one.
	status, out := e.send(t, "POST", `{"scores":[{`+tr+`,"name":"ok","value":1},{`+tr+`,"name":"bad"}]}`)
	if status != 400 || out["index"] != 1.0 {
		t.Fatalf("batch: %d %v", status, out)
	}
	if got := e.scores(t, traceA); len(got) != 0 {
		t.Fatalf("partial batch stored: %+v", got)
	}

	// Content type and size.
	req, _ := http.NewRequest("POST", e.srv.URL+"/v1/scores", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "text/plain")
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != 415 {
		t.Errorf("text/plain: %d", resp.StatusCode)
	}
	big := `{` + tr + `,"name":"x","value":1,"explanation":"` + strings.Repeat("e", 1<<20) + `"}`
	if status, _ := e.send(t, "POST", big); status != 413 {
		t.Errorf("1 MB body: %d", status)
	}
}

func TestScoreKinds(t *testing.T) {
	e := setup(t)
	e.mustSend(t, `{"trace_id":"`+traceA+`","name":"good","value":true}`)
	// A number under a boolean name is refused, also inside a batch.
	status, out := e.send(t, "POST", `{"trace_id":"`+traceB+`","name":"good","value":1}`)
	if status != 400 || !strings.Contains(out["error"].(string), "holds booleans") {
		t.Fatalf("number under boolean name: %d %v", status, out)
	}
	status, out = e.send(t, "POST", `{"scores":[{"trace_id":"`+traceB+`","name":"n","value":1},{"trace_id":"`+traceA+`","name":"n","value":false}]}`)
	if status != 400 || out["index"] != 1.0 {
		t.Fatalf("mixed batch: %d %v", status, out)
	}
	// A label only is fine under any name.
	e.mustSend(t, `{"trace_id":"`+traceB+`","name":"good","label":"meh"}`)
	// Replacing the only value of a name may change its kind.
	e.mustSend(t, `{"trace_id":"`+traceA+`","name":"good","value":3}`)

	// Delete; the kind is free again once no value of the name is left.
	if status, _ := e.send(t, "DELETE", `{"trace_id":"`+traceA+`","name":"good"}`); status != 200 {
		t.Fatalf("delete: %d", status)
	}
	if status, _ := e.send(t, "DELETE", `{"trace_id":"`+traceA+`","name":"good"}`); status != 404 {
		t.Fatalf("delete again: %d", status)
	}
	e.mustSend(t, `{"trace_id":"`+traceA+`","name":"good","value":true}`)
	if status, _ := e.send(t, "DELETE", `{"experiment_id":"nope","name":"good","value":1}`); status != 400 {
		t.Fatalf("delete with value: %d", status)
	}
}

func TestScoreFilterAndSummaries(t *testing.T) {
	e := setup(t)
	now := time.Now()
	ids := []string{strings.Repeat("1", 32), strings.Repeat("2", 32), strings.Repeat("3", 32), strings.Repeat("4", 32)}
	for i, id := range ids[:3] {
		e.post(t, llmTrace(id, []string{"app-a", "app-a", "app-b"}[i], "m", now.Add(-time.Hour), 1, 1, 1, ""))
	}
	e.post(t, llmTrace(ids[3], "app-a", "m", now.Add(-30*time.Hour), 1, 1, 1, "")) // previous window
	e.writer.Flush()
	e.mustSend(t, `{"scores":[
		{"trace_id":"`+ids[0]+`","name":"correctness","value":1},
		{"trace_id":"`+ids[1]+`","name":"correctness","value":4},
		{"trace_id":"`+ids[2]+`","span_id":"00f067aa0ba902b7","name":"correctness","value":5},
		{"trace_id":"`+ids[3]+`","name":"correctness","value":2},
		{"trace_id":"`+ids[0]+`","name":"ok","value":true},
		{"trace_id":"`+ids[1]+`","name":"ok","value":false},
		{"trace_id":"`+ids[2]+`","name":"ok","value":true},
		{"trace_id":"`+ids[0]+`","name":"verdict","label":"pass"},
		{"trace_id":"`+ids[1]+`","name":"verdict","label":"fail"},
		{"trace_id":"`+ids[2]+`","name":"verdict","label":"pass"},
		{"trace_id":"`+strings.Repeat("9", 32)+`","name":"correctness","value":0},
		{"experiment_id":"e1","name":"correctness","value":0}]}`)

	count := func(q string) int {
		var list listResp
		e.get(t, "/api/traces?"+q, 200, &list)
		return len(list.Traces)
	}
	for q, want := range map[string]int{
		"score=correctness":               4,
		"score=correctness&lt=4":          2, // 1 and the previous window's 2
		"score=correctness&lte=4":         3,
		"score=correctness&gt=4":          1, // a span score matches its trace
		"score=correctness&gte=4":         2,
		"score=correctness&eq=4":          1,
		"score=ok&eq=true":                2,
		"score=ok&eq=false":               1,
		"score=verdict&label=pass":        2,
		"score=verdict&label=fail":        1,
		"score=correctness&service=app-b": 1,
		"score=missing":                   0,
		"score=ok&lt=1":                   0, // number ops do not match booleans
	} {
		if got := count(q); got != want {
			t.Errorf("%s: %d traces, want %d", q, got, want)
		}
	}
	e.get(t, "/api/traces?score=correctness&lt=x", 400, nil)
	e.get(t, "/api/traces?score=correctness&lt=1&gt=0", 400, nil)

	var list struct {
		Scores []store.ScoreSummary `json:"scores"`
	}
	e.get(t, "/api/scores?range=24h", 200, &list)
	if len(list.Scores) != 3 {
		t.Fatalf("summaries %+v", list.Scores)
	}
	by := map[string]store.ScoreSummary{}
	for _, s := range list.Scores {
		by[s.Name] = s
	}
	c := by["correctness"]
	// The orphan score and the experiment score are left out.
	if c.Count != 3 || c.Values != 3 || c.IsBool || c.Avg == nil || !near(*c.Avg, 10.0/3) || c.Direction != "higher" {
		t.Errorf("correctness %+v", c)
	}
	if c.Previous.Count != 1 || c.Previous.Avg == nil || *c.Previous.Avg != 2 {
		t.Errorf("correctness previous %+v", c.Previous)
	}
	if o := by["ok"]; !o.IsBool || o.Avg == nil || !near(*o.Avg, 2.0/3) {
		t.Errorf("ok %+v", o)
	}
	if v := by["verdict"]; v.Values != 0 || v.Avg != nil || len(v.Labels) != 2 || v.Labels[0] != (store.LabelCount{Label: "pass", Count: 2}) {
		t.Errorf("verdict %+v", v)
	}
	var none struct {
		Scores    []store.ScoreSummary `json:"scores"`
		HasScores bool                 `json:"has_scores"`
	}
	e.get(t, "/api/scores?range=24h&service=nope", 200, &none)
	if len(none.Scores) != 0 || none.HasScores {
		t.Errorf("unknown project: %+v", none)
	}
	// A project whose scores are all older than the window.
	e.post(t, llmTrace(strings.Repeat("5", 32), "old-app", "m", now.Add(-72*time.Hour), 1, 1, 1, ""))
	e.writer.Flush()
	e.mustSend(t, `{"trace_id":"`+strings.Repeat("5", 32)+`","name":"correctness","value":3}`)
	e.get(t, "/api/scores?range=24h&service=old-app", 200, &none)
	if len(none.Scores) != 0 || !none.HasScores {
		t.Errorf("old scores only: %+v", none)
	}
	e.get(t, "/api/scores?range=24h&service=app-b", 200, &list)
	if len(list.Scores) != 3 || list.Scores[0].Count != 1 {
		t.Errorf("app-b %+v", list.Scores)
	}

	// Detail with its series.
	var d store.ScoreDetail
	e.get(t, "/api/scores/verdict?range=24h", 200, &d)
	if len(d.Series) != 24 {
		t.Fatalf("series %d buckets", len(d.Series))
	}
	var pass int64
	for _, b := range d.Series {
		pass += b.Labels["pass"]
	}
	if pass != 2 || d.Count != 3 {
		t.Errorf("verdict detail %+v", d)
	}
	e.get(t, "/api/scores/nothing?range=24h", 404, nil)
	e.get(t, "/api/scores/correctness?range=24h", 200, &d)
	if d.P10 == nil || *d.P10 != 1 {
		t.Errorf("correctness p10 %v", d.P10)
	}

	// Direction.
	req, _ := http.NewRequest("PUT", e.srv.URL+"/api/scores/correctness/direction", strings.NewReader(`{"direction":"lower"}`))
	req.Header.Set("Content-Type", "application/json")
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != 200 {
		t.Fatalf("set direction: %d", resp.StatusCode)
	}
	e.get(t, "/api/scores?range=24h", 200, &list)
	for _, s := range list.Scores {
		if s.Name == "correctness" && s.Direction != "lower" {
			t.Errorf("direction %q", s.Direction)
		}
	}
	req, _ = http.NewRequest("PUT", e.srv.URL+"/api/scores/correctness/direction", strings.NewReader(`{"direction":"up"}`))
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != 400 {
		t.Fatalf("bad direction: %d", resp.StatusCode)
	}
}
