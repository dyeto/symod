package store

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dyeto/symod/internal/model"
)

func TestListTracesQuery(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "symod.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	add := func(id, name, session, mdl string) {
		sp := model.Span{TraceID: id, SpanID: "0000000000000001", Name: name, Kind: model.KindLLM, Service: "svc",
			Model: mdl, SessionID: session, StartNs: 10, EndNs: 20, Status: model.StatusOK}
		if err := s.Insert(ctx, []model.Span{sp}, 100); err != nil {
			t.Fatal(err)
		}
	}
	add("aaaa0000000000000000000000000001", "travel-agent", "chat-42", "gpt-5")
	add("bbbb0000000000000000000000000002", "Support_Bot", "", "claude-opus-5-5")
	add("cccc0000000000000000000000000003", "50% off", "", "")

	for q, want := range map[string][]string{
		"":         {"travel-agent", "Support_Bot", "50% off"},
		"AGENT":    {"travel-agent"}, // name, case ignored
		"chat-4":   {"travel-agent"}, // session
		"opus":     {"Support_Bot"},  // model
		"BBBB00":   {"Support_Bot"},  // ID prefix
		"0001":     {},               // not inside the ID
		"_":        {"Support_Bot"},  // wildcards are literal
		"%":        {"50% off"},
		"  agent ": {"travel-agent"},
	} {
		got, _, err := s.ListTraces(ctx, ListFilter{Query: q})
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, tr := range got {
			names = append(names, tr.Name)
		}
		slices.Sort(names)
		w := slices.Clone(want)
		slices.Sort(w)
		if !slices.Equal(names, w) {
			t.Errorf("q=%q: got %v, want %v", q, names, w)
		}
	}
}
