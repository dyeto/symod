package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/dyeto/symod/internal/model"
)

func cost(c float64) *float64 { return &c }

// One chat call traced by LangChain (outer) and by the OpenAI instrumentation
// (inner) is counted once in the trace, the dashboard and the model stats.
func TestNestedLLMCountedOnce(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "symod.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	sp := func(trace, id, parent, kind string, in, out int64, c *float64) model.Span {
		return model.Span{TraceID: trace, SpanID: id, ParentID: parent, Name: id, Kind: kind, Service: "svc",
			Model: "m", StartNs: 10, EndNs: 20, Status: model.StatusOK, TokensIn: in, TokensOut: out, Cost: c}
	}
	t1, t2 := "00000000000000000000000000000001", "00000000000000000000000000000002"
	spans := []model.Span{
		// Inner span first: spans arrive in any order.
		sp(t1, "inner", "outer", model.KindLLM, 47, 55, cost(2)),
		sp(t1, "root", "", model.KindChain, 0, 0, nil),
		sp(t1, "outer", "root", model.KindLLM, 47, 55, cost(2)),
		sp(t1, "embed", "root", model.KindEmbedding, 9, 0, cost(1)),
		// The outer span has no usage: the inner one is counted.
		sp(t2, "root", "", model.KindChain, 0, 0, nil),
		sp(t2, "outer", "root", model.KindLLM, 0, 0, nil),
		sp(t2, "inner", "outer", model.KindLLM, 10, 5, cost(3)),
	}
	for _, x := range spans { // one span per batch, so each refresh sees part of the trace
		if err := s.Insert(ctx, []model.Span{x}, 100); err != nil {
			t.Fatal(err)
		}
	}

	for _, c := range []struct {
		id           string
		llm, in, out int64
		cost         float64
	}{{t1, 1, 56, 55, 3}, {t2, 1, 10, 5, 3}} {
		tr, _, err := s.GetTrace(ctx, c.id)
		if err != nil {
			t.Fatal(err)
		}
		if tr.LLMCount != int(c.llm) || tr.TokensIn != c.in || tr.TokensOut != c.out || tr.Cost != c.cost || tr.Unpriced != 0 {
			t.Errorf("trace %s: llm=%d tokens=%d/%d cost=%v unpriced=%d", c.id[31:], tr.LLMCount, tr.TokensIn, tr.TokensOut, tr.Cost, tr.Unpriced)
		}
	}

	st, err := s.GetStats(ctx, StatsFilter{FromNs: 0, ToNs: 1000, BucketNs: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if tt := st.Totals; tt.LLMCalls != 2 || tt.TokensIn != 66 || tt.TokensOut != 60 || tt.Cost != 6 {
		t.Errorf("totals: %+v", tt)
	}
	if len(st.Models) != 1 || st.Models[0].Calls != 3 || st.Models[0].TokensIn != 66 || st.Models[0].Cost != 6 {
		t.Errorf("models: %+v", st.Models)
	}
	if b := st.Series[0]; b.TokensIn != 66 || b.Cost != 6 {
		t.Errorf("series: %+v", b)
	}
}
