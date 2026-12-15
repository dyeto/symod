package api

import (
	"strings"
	"testing"
	"time"

	"github.com/dyeto/symod/internal/store"
)

func TestSessions(t *testing.T) {
	e := setup(t)
	// agent_run and error_run are two turns of sess-paris-01 (travel-agent).
	e.post(t, readFixture(t, "agent_run.json"))
	e.post(t, readFixture(t, "error_run.json"))
	session := `,{"key":"session.id","value":{"stringValue":"chat-42"}}`
	now := time.Now()
	e.post(t, llmTrace("aa000000000000000000000000000001", "support-bot", "claude-sonnet-4-5", now.Add(-time.Minute), 100, 10, 1, session))
	e.post(t, llmTrace("aa000000000000000000000000000002", "support-bot", "claude-sonnet-4-5", now, 200, 20, 1, session))
	e.post(t, llmTrace("aa000000000000000000000000000003", "support-bot", "claude-sonnet-4-5", now, 50, 5, 1, "")) // no session
	e.writer.Flush()

	var list struct {
		Sessions   []store.SessionSummary
		NextCursor string `json:"next_cursor"`
	}
	e.get(t, "/api/sessions", 200, &list)
	if len(list.Sessions) != 2 || list.NextCursor != "" {
		t.Fatalf("sessions: %+v", list)
	}
	chat, paris := list.Sessions[0], list.Sessions[1] // most recent first
	if chat.SessionID != "chat-42" || chat.Traces != 2 || chat.TokensIn != 300 || chat.Service != "support-bot" || chat.Cost <= 0 {
		t.Errorf("chat-42: %+v", chat)
	}
	if paris.SessionID != "sess-paris-01" || paris.Traces != 2 || paris.Errors != 1 || paris.Service != "travel-agent" {
		t.Errorf("sess-paris-01: %+v", paris)
	}

	// Paging and the project filter.
	e.get(t, "/api/sessions?limit=1", 200, &list)
	if len(list.Sessions) != 1 || list.Sessions[0].SessionID != "chat-42" || list.NextCursor == "" {
		t.Fatalf("page 1: %+v", list)
	}
	e.get(t, "/api/sessions?limit=1&cursor="+list.NextCursor, 200, &list)
	if len(list.Sessions) != 1 || list.Sessions[0].SessionID != "sess-paris-01" || list.NextCursor != "" {
		t.Fatalf("page 2: %+v", list)
	}
	e.get(t, "/api/sessions?service=travel-agent", 200, &list)
	if len(list.Sessions) != 1 || list.Sessions[0].SessionID != "sess-paris-01" {
		t.Fatalf("service filter: %+v", list)
	}
	e.get(t, "/api/sessions?cursor=nope", 400, nil)

	// One session: its turns in order, with the user's question and the answer.
	var got struct {
		Session store.SessionSummary
		Turns   []store.Turn
	}
	e.get(t, "/api/sessions/sess-paris-01", 200, &got)
	if got.Session.Traces != 2 || len(got.Turns) != 2 {
		t.Fatalf("session: %+v, %d turns", got.Session, len(got.Turns))
	}
	first, second := got.Turns[0], got.Turns[1]
	if first.TraceID != "4bf92f3577b34da6a3ce929d0e0e4736" ||
		!strings.HasPrefix(first.Input, "What's the weather in Paris") ||
		!strings.HasPrefix(first.Output, "Tomorrow in Paris") || first.Error != "" {
		t.Errorf("turn 1: %+v", first)
	}
	if second.Input != "Book Rivoli Rooms for 2 nights from Friday." ||
		second.Error != "PaymentGatewayError: card declined" || second.Status != "error" {
		t.Errorf("turn 2: %+v", second)
	}
	e.get(t, "/api/sessions/unknown", 404, nil)
}
