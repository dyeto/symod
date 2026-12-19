package store

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/dyeto/symod/internal/model"
)

// Scores are written while spans are: the score transaction must wait for
// the span writer instead of failing with SQLITE_BUSY.
func TestScoresWhileIngesting(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "symod.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			var spans []model.Span
			for j := 0; j < 50; j++ {
				spans = append(spans, model.Span{TraceID: fmt.Sprintf("%032x", i), SpanID: fmt.Sprintf("%016x", j+1),
					Name: "s", Kind: model.KindSpan, Service: "svc", StartNs: 1, EndNs: 2, Status: model.StatusOK})
			}
			if err := s.Insert(ctx, spans, time.Now().UnixNano()); err != nil {
				t.Error(err)
				return
			}
			// A short pause, like real traffic: without it the writer holds the
			// lock almost all the time, and under -race on a busy machine a score
			// can wait past busy_timeout, which tests the machine, not the code.
			time.Sleep(time.Millisecond)
		}
	}()
	one := 1.0
	for i := 0; i < 300; i++ {
		err := s.PutScores(ctx, []ScoreWrite{{Scope: ScopeTrace, Target: fmt.Sprintf("%032x", i), Name: "n", Value: &one, Source: "code"}}, time.Now().UnixNano())
		if err != nil {
			close(stop)
			wg.Wait()
			t.Fatalf("score %d: %v", i, err)
		}
	}
	close(stop)
	wg.Wait()
}
