package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/dyeto/symod/internal/model"
)

// SessionSummary is one row of the session list: the traces that share a
// session.id, added up.
type SessionSummary struct {
	SessionID string `json:"session_id"`
	// Service is the project of the session's traces (the first by name if they differ).
	Service string `json:"service"`
	Traces  int    `json:"traces"`
	Errors  int    `json:"errors"`
	StartNs int64  `json:"start_ns"`
	EndNs   int64  `json:"end_ns"`
	// LastNs is when the latest trace started: the list is ordered by it.
	LastNs    int64   `json:"last_ns"`
	TokensIn  int64   `json:"tokens_in"`
	TokensOut int64   `json:"tokens_out"`
	Cost      float64 `json:"cost"`
	Unpriced  int     `json:"unpriced"`
}

const sessionCols = `session_id, MIN(service), COUNT(*), SUM(status = 'error'), MIN(start_ns), MAX(end_ns),
	MAX(start_ns), SUM(tokens_in), SUM(tokens_out), SUM(cost), SUM(unpriced)`

func scanSession(sc interface{ Scan(...any) error }) (SessionSummary, error) {
	var s SessionSummary
	err := sc.Scan(&s.SessionID, &s.Service, &s.Traces, &s.Errors, &s.StartNs, &s.EndNs,
		&s.LastNs, &s.TokensIn, &s.TokensOut, &s.Cost, &s.Unpriced)
	return s, err
}

// SessionFilter selects sessions for the list.
type SessionFilter struct {
	Service string
	Limit   int
	// Cursor continues after the last row of the previous page: "<last_ns>:<session_id>".
	Cursor string
}

// ListSessions returns sessions, most recently active first, and the cursor
// for the next page ("" if none). With a service, only that project's traces
// are counted.
func (s *Store) ListSessions(ctx context.Context, f SessionFilter) ([]SessionSummary, string, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 50
	}
	q := `SELECT ` + sessionCols + ` FROM traces WHERE session_id != ''`
	var args []any
	if f.Service != "" {
		q += " AND service = ?"
		args = append(args, f.Service)
	}
	q += " GROUP BY session_id"
	if f.Cursor != "" {
		v, id, ok := strings.Cut(f.Cursor, ":")
		// An aggregate has no column affinity, so the time must be bound as an
		// integer: SQLite orders any integer before any text.
		ns, err := strconv.ParseInt(v, 10, 64)
		if !ok || err != nil {
			return nil, "", ErrBadCursor
		}
		q += " HAVING MAX(start_ns) < ? OR (MAX(start_ns) = ? AND session_id < ?)"
		args = append(args, ns, ns, id)
	}
	q += " ORDER BY MAX(start_ns) DESC, session_id DESC LIMIT ?"
	args = append(args, f.Limit+1)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := []SessionSummary{}
	for rows.Next() {
		ss, err := scanSession(rows)
		if err != nil {
			return nil, "", err
		}
		out = append(out, ss)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > f.Limit {
		out = out[:f.Limit]
		last := out[len(out)-1]
		next = fmt.Sprintf("%d:%s", last.LastNs, last.SessionID)
	}
	return out, next, nil
}

// Turn is one trace of a session, with the text a reader needs to follow the
// conversation: what the user asked and what the model answered.
type Turn struct {
	TraceSummary
	Input  string `json:"input"`
	Output string `json:"output"`
	// Error is the message of the first span that failed, if any.
	Error string `json:"error,omitempty"`
	// Tools are the first MaxTurnTools tool calls, in order; ToolCount counts
	// them all. Their arguments and results stay in the trace.
	Tools []TurnTool `json:"tools"`
}

// TurnTool is one tool call of a turn.
type TurnTool struct {
	SpanID  string `json:"span_id"`
	Name    string `json:"name"`
	StartNs int64  `json:"start_ns"`
	EndNs   int64  `json:"end_ns"`
	Status  string `json:"status"`
}

// MaxTurns caps the turns GetSession returns; the summary still counts them all.
const MaxTurns = 500

// MaxTurnTools caps the tool calls listed per turn.
const MaxTurnTools = 200

// turnTextMax caps each turn's input and output; the trace holds the full text.
const turnTextMax = 8000

// GetSession returns a session summary and its first MaxTurns traces, oldest
// first. It returns sql.ErrNoRows if no trace has this session ID.
func (s *Store) GetSession(ctx context.Context, sessionID string) (*SessionSummary, []Turn, error) {
	if sessionID == "" {
		return nil, nil, sql.ErrNoRows
	}
	sum, err := scanSession(s.db.QueryRowContext(ctx,
		`SELECT `+sessionCols+` FROM traces WHERE session_id = ? GROUP BY session_id`, sessionID))
	if err != nil {
		return nil, nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT trace_id, name, service, root_kind, start_ns, end_ns,
		status, span_count, llm_count, tool_count, tokens_in, tokens_out, model, session_id, cost, unpriced
		FROM traces WHERE session_id = ? ORDER BY start_ns, trace_id LIMIT ?`, sessionID, MaxTurns)
	if err != nil {
		return nil, nil, err
	}
	turns := []Turn{}
	for rows.Next() {
		var t Turn
		if err := rows.Scan(&t.TraceID, &t.Name, &t.Service, &t.RootKind, &t.StartNs, &t.EndNs,
			&t.Status, &t.SpanCount, &t.LLMCount, &t.ToolCount, &t.TokensIn, &t.TokensOut,
			&t.Model, &t.SessionID, &t.Cost, &t.Unpriced); err != nil {
			rows.Close()
			return nil, nil, err
		}
		turns = append(turns, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	for i := range turns {
		if err := s.fillTurn(ctx, &turns[i]); err != nil {
			return nil, nil, err
		}
	}
	return &sum, turns, nil
}

// fillTurn sets a turn's input, output, error and tool calls from its spans. The input is
// the last user message the first LLM call received (frameworks resend the
// whole history, so earlier user messages belong to earlier turns); the output
// is the last message with text the last LLM call returned. Without LLM
// messages, both fall back to the root span's input and output.
func (s *Store) fillTurn(ctx context.Context, t *Turn) error {
	t.Tools = []TurnTool{}
	rows, err := s.db.QueryContext(ctx, `SELECT s.kind, s.parent_id = '', s.status, s.status_message,
		CASE WHEN s.kind = 'llm' OR s.parent_id = '' THEN COALESCE(p.data, '{}') ELSE '' END,
		s.span_id, s.start_ns, s.end_ns,
		CASE WHEN s.kind = 'tool' THEN COALESCE(NULLIF(json_extract(p.data, '$.tool.name'), ''), s.name) ELSE '' END
		FROM spans s LEFT JOIN payloads p ON p.trace_id = s.trace_id AND p.span_id = s.span_id
		WHERE s.trace_id = ? AND (s.kind IN ('llm', 'tool') OR s.parent_id = '' OR s.status = 'error')
		ORDER BY s.start_ns, s.span_id`, t.TraceID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var root, firstLLM, lastLLM *model.Payload
	for rows.Next() {
		var kind, status, msg, data string
		var isRoot bool
		var tool TurnTool
		if err := rows.Scan(&kind, &isRoot, &status, &msg, &data, &tool.SpanID, &tool.StartNs, &tool.EndNs, &tool.Name); err != nil {
			return err
		}
		if kind == model.KindTool && len(t.Tools) < MaxTurnTools {
			tool.Status = status
			t.Tools = append(t.Tools, tool)
		}
		if status == model.StatusError && t.Error == "" {
			t.Error = msg
		}
		if !isRoot && kind != model.KindLLM {
			continue
		}
		var p model.Payload
		if err := json.Unmarshal([]byte(data), &p); err != nil {
			return fmt.Errorf("decode payload: %w", err)
		}
		if isRoot && root == nil {
			root = &p
		}
		if kind == model.KindLLM {
			if firstLLM == nil {
				firstLLM = &p
			}
			lastLLM = &p
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if firstLLM != nil {
		for _, m := range firstLLM.MessagesIn {
			if (m.Role == "user" || m.Role == "human") && m.Content != "" {
				t.Input = m.Content
			}
		}
	}
	if lastLLM != nil {
		for _, m := range lastLLM.MessagesOut {
			if m.Content != "" {
				t.Output = m.Content
			}
		}
	}
	if root != nil {
		if t.Input == "" {
			t.Input = root.Input
		}
		if t.Output == "" {
			t.Output = root.Output
		}
	}
	if t.Status == model.StatusError && t.Error == "" {
		t.Error = "Error"
	}
	t.Input, t.Output = clip(t.Input), clip(t.Output)
	return nil
}

func clip(s string) string {
	if len(s) <= turnTextMax {
		return s
	}
	cut := turnTextMax
	for cut > 0 && (s[cut]&0xC0) == 0x80 { // don't split a UTF-8 sequence
		cut--
	}
	return s[:cut] + "…"
}
