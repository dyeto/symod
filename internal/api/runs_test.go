package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dyeto/symod/internal/store"
)

// do sends a JSON request and returns the status and the body.
func (e *env) do(t *testing.T, method, path, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func runAttrs(id, name, item string) string {
	s := ""
	if id != "" {
		s += fmt.Sprintf(`,{"key":"symod.experiment.id","value":{"stringValue":%q}}`, id)
	}
	if name != "" {
		s += fmt.Sprintf(`,{"key":"symod.experiment.name","value":{"stringValue":%q}}`, name)
	}
	if item != "" {
		s += fmt.Sprintf(`,{"key":"symod.experiment.item.id","value":{"stringValue":%q}}`, item)
	}
	return s
}

// Two runs with the same name stay apart: list, detail, scores, metadata.
func TestExperimentRuns(t *testing.T) {
	e := setup(t)
	t0 := time.Now().Add(-time.Hour)
	// r1 is announced first, with its metadata; r2 is created by its spans.
	if st, body := e.do(t, "PUT", "/v1/experiments/r1", `{"name":"eval","service":"app","metadata":{"model":"m1","temperature":0}}`); st != 200 {
		t.Fatalf("put r1: %d %s", st, body)
	}
	e.post(t, itemTrace(tid(1), "app", t0, time.Second, 1, "Q1", "A1", runAttrs("r1", "eval", "q1")))
	e.post(t, itemTrace(tid(2), "app", t0, time.Second, 1, "Q2", "A2", runAttrs("r1", "eval", "q2")))
	e.post(t, itemTrace(tid(3), "app", t0.Add(time.Minute), time.Second, 1, "Q1", "B1", runAttrs("r2", "eval", "q1")))
	e.post(t, itemTrace(tid(4), "app", t0.Add(time.Minute), time.Second, 1, "Q2", "B2", runAttrs("r2", "eval", "q2")))
	// Another name, another project; an ID without a name; the reserved ID.
	e.post(t, itemTrace(tid(5), "other", t0, time.Second, 1, "x", "y", runAttrs("o1", "other-eval", "z")))
	e.post(t, itemTrace(tid(6), "app", t0, time.Second, 1, "x", "y", runAttrs("lone", "", "z")))
	e.post(t, itemTrace(tid(7), "app", t0, time.Second, 1, "x", "y", runAttrs("compare", "", "z")))
	e.writer.Flush()
	if st, body := e.do(t, "PUT", "/v1/experiments/r2", `{"name":"renamed","ended":true}`); st != 200 {
		t.Fatalf("put r2: %d %s", st, body)
	}
	e.mustSend(t, `{"scores":[
		{"trace_id":"`+tid(1)+`","name":"correct","value":1},
		{"trace_id":"`+tid(3)+`","name":"correct","value":0},
		{"experiment_id":"r1","name":"f1","value":0.5},
		{"experiment_id":"r2","name":"f1","value":0.9}]}`)

	var list struct {
		Experiments []store.ExperimentSummary
		NextCursor  string `json:"next_cursor"`
	}
	e.get(t, "/api/experiments?name=eval", 200, &list)
	// r1 was created by PUT (now), r2 by its spans (an hour ago): newest first.
	if len(list.Experiments) != 2 || list.Experiments[0].ID != "r1" || list.Experiments[1].ID != "r2" {
		t.Fatalf("runs of eval: %+v", list.Experiments)
	}
	r1, r2 := list.Experiments[0], list.Experiments[1]
	if r2.Name != "eval" || r2.Items != 2 || r2.EndedNs == nil || len(r2.Scores) != 1 || r2.Scores[0].Value != 0.9 {
		t.Errorf("r2 (keeps its first name, ended, own score): %+v", r2)
	}
	if r1.EndedNs != nil || len(r1.Scores) != 1 || r1.Scores[0].Value != 0.5 || string(r1.Metadata) != `{"model":"m1","temperature":0}` {
		t.Errorf("r1: %+v metadata %s", r1, r1.Metadata)
	}
	e.get(t, "/api/experiments?service=other", 200, &list)
	if len(list.Experiments) != 1 || list.Experiments[0].ID != "o1" {
		t.Errorf("service: %+v", list.Experiments)
	}
	e.get(t, "/api/experiments?service=app&limit=1", 200, &list)
	if len(list.Experiments) != 1 || list.NextCursor == "" {
		t.Fatalf("page: %+v", list)
	}

	var names struct{ Names []store.ExperimentName }
	e.get(t, "/api/experiment-names?service=app", 200, &names)
	got := map[string]int{}
	for _, n := range names.Names {
		got[n.Name] = n.Runs
	}
	if len(got) != 2 || got["eval"] != 2 || got["lone"] != 1 {
		t.Errorf("names: %+v", names.Names)
	}

	var d store.ExperimentDetail
	e.get(t, "/api/experiments/r2", 200, &d)
	if len(d.Items) != 2 || len(d.OtherRuns) != 1 || d.OtherRuns[0].ID != "r1" {
		t.Errorf("detail: %d items, other runs %+v", len(d.Items), d.OtherRuns)
	}

	var cmp store.ExperimentComparison
	e.get(t, "/api/experiments/compare?a=r1&b=r2", 200, &cmp)
	if cmp.Both != 2 || len(cmp.Changes) != 1 || cmp.Changes[0].Worse != 1 {
		t.Errorf("compare: both %d changes %+v", cmp.Both, cmp.Changes)
	}

	var tr struct{ Trace store.TraceSummary }
	e.get(t, "/api/traces/"+tid(3), 200, &tr)
	if tr.Trace.ExperimentID != "r2" || tr.Trace.ExperimentName != "eval" {
		t.Errorf("trace: %q %q", tr.Trace.ExperimentID, tr.Trace.ExperimentName)
	}
	var traces struct{ Traces []store.TraceSummary }
	e.get(t, "/api/traces?experiment_id=r1", 200, &traces)
	if len(traces.Traces) != 2 || traces.Traces[0].ExperimentName != "eval" {
		t.Errorf("trace filter: %+v", traces.Traces)
	}
	tr.Trace = store.TraceSummary{}
	e.get(t, "/api/traces/"+tid(6), 200, &tr)
	if tr.Trace.ExperimentID != "lone" || tr.Trace.ExperimentName != "lone" {
		t.Errorf("ID without a name: %+v", tr.Trace)
	}
	tr.Trace = store.TraceSummary{}
	e.get(t, "/api/traces/"+tid(7), 200, &tr)
	if tr.Trace.ExperimentID != "" || tr.Trace.Item != "" {
		t.Errorf("reserved ID: %+v", tr.Trace)
	}
	e.get(t, "/api/experiments/nope", 404, nil)
}

func TestPutExperimentValidation(t *testing.T) {
	e := setup(t)
	for _, c := range []struct {
		path, body string
		status     int
		want       string
	}{
		{"/v1/experiments/compare", `{"name":"x"}`, 400, "compare"},
		{"/v1/experiments/" + strings.Repeat("r", 201), `{"name":"x"}`, 400, "1 to 200"},
		{"/v1/experiments/r", `{}`, 400, "name"},
		{"/v1/experiments/r", `{"name":"  "}`, 400, "name"},
		{"/v1/experiments/r", `{"name":"x","metadata":[1]}`, 400, "JSON object"},
		{"/v1/experiments/r", `{"name":"x","metadata":{"a":"` + strings.Repeat("a", 70<<10) + `"}}`, 400, "64 KB"},
		{"/v1/experiments/r", `{"name":"x","meta":{}}`, 400, "unknown field"},
		{"/v1/experiments/r", `{"name":"x","metadata":null}`, 200, ""},
	} {
		st, body := e.do(t, "PUT", c.path, c.body)
		if st != c.status || !strings.Contains(body, c.want) {
			t.Errorf("%s %.60s: %d %s", c.path, c.body, st, body)
		}
	}
	req, _ := http.NewRequest("PUT", e.srv.URL+"/v1/experiments/r", strings.NewReader(`{"name":"x"}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("no content type: %d", resp.StatusCode)
	}
	// Metadata sent again replaces it; an update without it keeps it.
	e.do(t, "PUT", "/v1/experiments/m", `{"name":"x","metadata":{"a":1}}`)
	e.do(t, "PUT", "/v1/experiments/m", `{"name":"x","metadata":{"b":2}}`)
	e.do(t, "PUT", "/v1/experiments/m", `{"name":"x","ended":true}`)
	var d store.ExperimentDetail
	e.get(t, "/api/experiments/m", 200, &d)
	if string(d.Experiment.Metadata) != `{"b":2}` || d.Experiment.EndedNs == nil || d.Experiment.Items != 0 {
		t.Errorf("run without traces: %+v", d.Experiment)
	}
}

// Deleting a run removes its traces and their scores, its own scores and
// the run, and nothing else.
func TestDeleteExperiment(t *testing.T) {
	e := setup(t)
	t0 := time.Now().Add(-time.Hour)
	e.post(t, itemTrace(tid(1), "app", t0, time.Second, 1, "Q1", "A1", runAttrs("r1", "eval", "q1")))
	e.post(t, itemTrace(tid(2), "app", t0, time.Second, 1, "Q2", "A2", runAttrs("r1", "eval", "")))
	e.post(t, itemTrace(tid(3), "app", t0, time.Second, 1, "Q1", "B1", runAttrs("r2", "eval", "q1")))
	e.post(t, itemTrace(tid(4), "app", t0, time.Second, 1, "x", "y", ""))
	e.writer.Flush()
	e.mustSend(t, `{"scores":[
		{"trace_id":"`+tid(1)+`","name":"correct","value":1},
		{"trace_id":"`+tid(1)+`","span_id":"00000000000000a2","name":"span_ok","value":true},
		{"trace_id":"`+tid(3)+`","name":"correct","value":0},
		{"trace_id":"`+tid(4)+`","name":"correct","value":1},
		{"experiment_id":"r1","name":"f1","value":0.5},
		{"experiment_id":"r2","name":"f1","value":0.9}]}`)

	st, body := e.do(t, "DELETE", "/api/experiments/r1", `{}`)
	var out map[string]int
	json.Unmarshal([]byte(body), &out)
	if st != 200 || out["deleted_traces"] != 2 {
		t.Fatalf("delete: %d %s", st, body)
	}
	e.get(t, "/api/experiments/r1", 404, nil)
	e.get(t, "/api/traces/"+tid(1), 404, nil)
	e.get(t, "/api/traces/"+tid(2), 404, nil)
	var d store.ExperimentDetail
	e.get(t, "/api/experiments/r2", 200, &d)
	if d.Experiment.Items != 1 || len(d.Experiment.Scores) != 1 || len(d.OtherRuns) != 0 {
		t.Errorf("r2 left: %+v", d)
	}
	var tr struct {
		Trace  store.TraceSummary
		Scores []store.Score
	}
	e.get(t, "/api/traces/"+tid(4), 200, &tr)
	if len(tr.Scores) != 1 {
		t.Errorf("other trace scores: %+v", tr.Scores)
	}
	if st, _ := e.do(t, "DELETE", "/api/experiments/r1", `{}`); st != 404 {
		t.Errorf("delete again: %d", st)
	}
	// The deleted traces' scores are gone too, span scores included.
	if left, err := e.store.TraceScores(context.Background(), tid(1)); err != nil || len(left) != 0 {
		t.Errorf("scores of a deleted trace: %+v %v", left, err)
	}
}
