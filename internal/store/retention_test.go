package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyeto/symod/internal/model"
)

func rootSpan(traceID string, start time.Time, session, expID string) model.Span {
	ns := start.UnixNano()
	return model.Span{TraceID: traceID, SpanID: "00000000000000a1", Name: "root", Kind: model.KindChain,
		Service: "app", StartNs: ns, EndNs: ns + int64(time.Second), Status: model.StatusOK,
		SessionID: session, ExperimentID: expID, ExperimentName: expID}
}

func childSpan(traceID string, start time.Time) model.Span {
	ns := start.UnixNano()
	return model.Span{TraceID: traceID, SpanID: "00000000000000a2", ParentID: "00000000000000a1", Name: "llm",
		Kind: model.KindLLM, Service: "app", StartNs: ns, EndNs: ns + 1, Status: model.StatusOK}
}

func traceExists(t *testing.T, s *Store, id string) bool {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM traces WHERE trace_id = ?1) + (SELECT COUNT(*) FROM spans WHERE trace_id = ?1)
		+ (SELECT COUNT(*) FROM payloads WHERE trace_id = ?1)`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func countScores(t *testing.T, s *Store, scope, target string) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM scores WHERE scope = ? AND target = ?`, scope, target).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDeleteOldTraces(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "symod.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	now := time.Now()
	old, recent := now.Add(-48*time.Hour), now.Add(-time.Hour)
	tr := func(n int) string { return fmt.Sprintf("%032x", n) }

	spans := []model.Span{
		rootSpan(tr(1), old, "s1", ""), childSpan(tr(1), old), // old, session s1 left without traces
		rootSpan(tr(2), old, "s3", ""),    // old, session s3 still has tr(4)
		rootSpan(tr(3), old, "", "run-1"), // old but in an experiment: kept
		childSpan(tr(3), old),             // its child carries no experiment ID
		rootSpan(tr(4), recent, "s3", ""), // recent: kept
	}
	// More than one batch of old traces.
	for i := 0; i < deleteBatch+20; i++ {
		spans = append(spans, rootSpan(tr(1000+i), old.Add(time.Duration(i)*time.Millisecond), "", ""))
	}
	if err := s.Insert(ctx, spans, now.UnixNano()); err != nil {
		t.Fatal(err)
	}
	v := func(f float64) *float64 { return &f }
	if err := s.PutScores(ctx, []ScoreWrite{
		{Scope: ScopeTrace, Target: tr(1), Name: "ok", Value: v(1), Source: "code"},
		{Scope: ScopeSpan, Target: tr(1), SpanID: "00000000000000a2", Name: "ok", Value: v(1), Source: "code"},
		{Scope: ScopeTrace, Target: tr(3), Name: "ok", Value: v(1), Source: "code"},
		{Scope: ScopeTrace, Target: tr(4), Name: "ok", Value: v(1), Source: "code"},
		{Scope: ScopeSession, Target: "s1", Name: "ok", Value: v(1), Source: "code"},
		{Scope: ScopeSession, Target: "s2", Name: "ok", Value: v(1), Source: "code"}, // sent before its traces
		{Scope: ScopeSession, Target: "s3", Name: "ok", Value: v(1), Source: "code"},
		{Scope: ScopeExperiment, Target: "run-1", Name: "f1", Value: v(1), Source: "code"},
	}, now.UnixNano()); err != nil {
		t.Fatal(err)
	}

	res, err := s.DeleteOldTraces(ctx, now.Add(-24*time.Hour).UnixNano())
	if err != nil {
		t.Fatal(err)
	}
	if res.Traces != 2+deleteBatch+20 || res.SessionScores != 1 {
		t.Errorf("result: %+v", res)
	}
	for id, want := range map[string]bool{tr(1): false, tr(2): false, tr(1000): false, tr(1000 + deleteBatch + 19): false, tr(3): true, tr(4): true} {
		if got := traceExists(t, s, id); got != want {
			t.Errorf("trace %s exists: %v, want %v", id, got, want)
		}
	}
	for _, c := range []struct {
		scope, target string
		want          int
	}{
		{ScopeTrace, tr(1), 0}, {ScopeSpan, tr(1), 0}, {ScopeTrace, tr(3), 1}, {ScopeTrace, tr(4), 1},
		{ScopeSession, "s1", 0}, {ScopeSession, "s2", 1}, {ScopeSession, "s3", 1}, {ScopeExperiment, "run-1", 1},
	} {
		if got := countScores(t, s, c.scope, c.target); got != c.want {
			t.Errorf("%s scores of %s: %d, want %d", c.scope, c.target, got, c.want)
		}
	}
	// The experiment run and its child spans are untouched.
	var spanCount int
	s.db.QueryRow(`SELECT COUNT(*) FROM spans WHERE trace_id = ?`, tr(3)).Scan(&spanCount)
	if spanCount != 2 {
		t.Errorf("experiment trace spans: %d", spanCount)
	}
	if res, err := s.DeleteOldTraces(ctx, now.Add(-24*time.Hour).UnixNano()); err != nil || res.Traces != 0 {
		t.Errorf("second pass: %+v %v", res, err)
	}
}
