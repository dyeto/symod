// Package store keeps spans and traces in SQLite.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	_ "modernc.org/sqlite"

	"github.com/dyeto/symod/internal/model"
)

const schema = `
CREATE TABLE IF NOT EXISTS spans (
	trace_id       TEXT NOT NULL,
	span_id        TEXT NOT NULL,
	parent_id      TEXT NOT NULL DEFAULT '',
	name           TEXT NOT NULL,
	kind           TEXT NOT NULL,
	service        TEXT NOT NULL,
	model          TEXT NOT NULL DEFAULT '',
	start_ns       INTEGER NOT NULL,
	end_ns         INTEGER NOT NULL,
	status         TEXT NOT NULL,
	status_message TEXT NOT NULL DEFAULT '',
	tokens_in      INTEGER NOT NULL DEFAULT 0,
	tokens_out     INTEGER NOT NULL DEFAULT 0,
	session_id     TEXT NOT NULL DEFAULT '',
	cache_read     INTEGER NOT NULL DEFAULT 0,
	cache_write    INTEGER NOT NULL DEFAULT 0,
	cost           REAL,
	experiment_id  TEXT NOT NULL DEFAULT '',
	item           TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (trace_id, span_id)
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS payloads (
	trace_id TEXT NOT NULL,
	span_id  TEXT NOT NULL,
	data     TEXT NOT NULL,
	PRIMARY KEY (trace_id, span_id)
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS traces (
	trace_id       TEXT PRIMARY KEY,
	name           TEXT NOT NULL,
	service        TEXT NOT NULL,
	root_kind      TEXT NOT NULL,
	start_ns       INTEGER NOT NULL,
	end_ns         INTEGER NOT NULL,
	status         TEXT NOT NULL,
	span_count     INTEGER NOT NULL,
	llm_count      INTEGER NOT NULL,
	tool_count     INTEGER NOT NULL,
	tokens_in      INTEGER NOT NULL,
	tokens_out     INTEGER NOT NULL,
	model          TEXT NOT NULL,
	session_id     TEXT NOT NULL,
	ingested_at    INTEGER NOT NULL,
	cost           REAL NOT NULL DEFAULT 0,
	unpriced       INTEGER NOT NULL DEFAULT 0,
	experiment_id  TEXT NOT NULL DEFAULT '',
	item           TEXT NOT NULL DEFAULT ''
) WITHOUT ROWID;

CREATE INDEX IF NOT EXISTS traces_start ON traces (start_ns DESC, trace_id);
CREATE INDEX IF NOT EXISTS traces_service_start ON traces (service, start_ns DESC);
CREATE INDEX IF NOT EXISTS traces_session ON traces (session_id, start_ns) WHERE session_id != '';
CREATE INDEX IF NOT EXISTS spans_tool ON spans (name, status, trace_id) WHERE kind = 'tool';
CREATE INDEX IF NOT EXISTS traces_experiment ON traces (experiment_id, start_ns) WHERE experiment_id != '';
-- Retention skips experiment traces: without this index it would scan past
-- the old ones on every batch.
CREATE INDEX IF NOT EXISTS traces_retention ON traces (start_ns) WHERE experiment_id = '';

-- One row per experiment run. Its traces point to it by experiment_id.
CREATE TABLE IF NOT EXISTS experiments (
	id         TEXT PRIMARY KEY,
	name       TEXT NOT NULL,
	service    TEXT NOT NULL DEFAULT '',
	metadata   TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	ended_at   INTEGER
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS experiments_name ON experiments (name, created_at);
CREATE INDEX IF NOT EXISTS experiments_created ON experiments (created_at DESC, id);
`

// Store is the SQLite-backed span store.
type Store struct {
	db *sql.DB
	// writeMu queues the frequent writes (spans, scores) in this process.
	// SQLite lets one writer in at a time but does not serve waiters in
	// order: under steady ingest, a score could keep missing the lock until
	// busy_timeout. A Go mutex hands the lock to a waiter that waited over
	// 1ms, so no write starves; busy_timeout still covers other writers.
	writeMu sync.Mutex
}

// Open opens (and creates if needed) the database at path.
func Open(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create data dir: %w", err)
		}
	}
	q := url.Values{}
	for _, p := range []string{"journal_mode(WAL)", "synchronous(NORMAL)", "busy_timeout(5000)", "foreign_keys(ON)"} {
		q.Add("_pragma", p)
	}
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema + authSchema + scoreSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("init schema: %w", err)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Insert stores spans (replacing any with the same IDs) and refreshes the
// summary of every trace they belong to, in one transaction.
func (s *Store) Insert(ctx context.Context, spans []model.Span, nowNs int64) error {
	if len(spans) == 0 {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	spanStmt, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO spans
		(trace_id, span_id, parent_id, name, kind, service, model, start_ns, end_ns,
		 status, status_message, tokens_in, tokens_out, session_id, cache_read, cache_write, cost,
		 experiment_id, item)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer spanStmt.Close()
	payStmt, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO payloads (trace_id, span_id, data) VALUES (?,?,?)`)
	if err != nil {
		return err
	}
	defer payStmt.Close()
	// The span that names an experiment creates its run; a run created first
	// by PUT /v1/experiments gets the span's project if it had none.
	expStmt, err := tx.PrepareContext(ctx, `INSERT INTO experiments (id, name, service, created_at) VALUES (?,?,?,?)
		ON CONFLICT (id) DO UPDATE SET service = excluded.service WHERE experiments.service = ''`)
	if err != nil {
		return err
	}
	defer expStmt.Close()

	traces := map[string]bool{}
	for _, sp := range spans {
		if _, err := spanStmt.ExecContext(ctx, sp.TraceID, sp.SpanID, sp.ParentID, sp.Name, sp.Kind,
			sp.Service, sp.Model, sp.StartNs, sp.EndNs, sp.Status, sp.StatusMessage,
			sp.TokensIn, sp.TokensOut, sp.SessionID, sp.CacheRead, sp.CacheWrite, sp.Cost,
			sp.ExperimentID, sp.Item); err != nil {
			return fmt.Errorf("insert span: %w", err)
		}
		if sp.ExperimentID != "" {
			name := sp.ExperimentName
			if name == "" {
				name = sp.ExperimentID
			}
			if _, err := expStmt.ExecContext(ctx, sp.ExperimentID, name, sp.Service, sp.StartNs); err != nil {
				return fmt.Errorf("insert experiment: %w", err)
			}
		}
		data, err := json.Marshal(sp.Payload)
		if err != nil {
			return err
		}
		if _, err := payStmt.ExecContext(ctx, sp.TraceID, sp.SpanID, string(data)); err != nil {
			return fmt.Errorf("insert payload: %w", err)
		}
		traces[sp.TraceID] = true
	}
	for id := range traces {
		if err := refreshTrace(ctx, tx, id, nowNs); err != nil {
			return fmt.Errorf("refresh trace: %w", err)
		}
	}
	return tx.Commit()
}

// One model call can be traced twice: by LangChain's instrumentation and,
// inside it, by the provider's (OpenAI, Anthropic), as an LLM span within an
// LLM span. Totals count it once, as the outer span, unless the outer one
// carries no usage. These conditions take the spans of a query as s.
const (
	// nestedLLM: an LLM span inside an LLM span. Not counted as a call.
	nestedLLM = `(s.kind = 'llm' AND EXISTS (SELECT 1 FROM spans p WHERE p.trace_id = s.trace_id
		AND p.span_id = s.parent_id AND p.kind = 'llm'))`
	// dupUsage: a nested LLM span whose parent has usage. Its tokens and cost are not counted.
	dupUsage = `(s.kind = 'llm' AND EXISTS (SELECT 1 FROM spans p WHERE p.trace_id = s.trace_id
		AND p.span_id = s.parent_id AND p.kind = 'llm' AND (p.tokens_in + p.tokens_out > 0 OR p.cost IS NOT NULL)))`
)

// refreshTrace recomputes a trace summary from its spans. Spans may arrive in
// any order and in several batches, so the summary is always rebuilt whole.
// The root is the earliest span without a parent in the trace, or else the
// earliest span. The session, experiment ID and item are those of the earliest
// span that has one (the root, when it is set as documented).
func refreshTrace(ctx context.Context, tx *sql.Tx, traceID string, nowNs int64) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO traces (trace_id, name, service, root_kind, start_ns, end_ns, status, span_count,
			llm_count, tool_count, tokens_in, tokens_out, model, session_id, ingested_at, cost, unpriced,
			experiment_id, item)
		SELECT
			s.trace_id,
			root.name, root.service, root.kind,
			MIN(s.start_ns), MAX(s.end_ns),
			CASE WHEN SUM(s.status = 'error') > 0 THEN 'error'
			     WHEN SUM(s.status = 'ok') > 0 THEN 'ok' ELSE 'unset' END,
			COUNT(*),
			SUM(s.kind = 'llm' AND NOT `+nestedLLM+`), SUM(s.kind = 'tool'),
			SUM(CASE WHEN `+dupUsage+` THEN 0 ELSE s.tokens_in END),
			SUM(CASE WHEN `+dupUsage+` THEN 0 ELSE s.tokens_out END),
			COALESCE((SELECT model FROM spans WHERE trace_id = s.trace_id AND model != ''
			          ORDER BY start_ns LIMIT 1), ''),
			COALESCE((SELECT session_id FROM spans WHERE trace_id = s.trace_id AND session_id != ''
			          ORDER BY start_ns LIMIT 1), ''),
			COALESCE((SELECT ingested_at FROM traces WHERE trace_id = s.trace_id), ?2),
			COALESCE(SUM(CASE WHEN `+dupUsage+` THEN 0 ELSE s.cost END), 0),
			SUM(s.tokens_in + s.tokens_out > 0 AND s.cost IS NULL AND NOT `+dupUsage+`),
			COALESCE((SELECT experiment_id FROM spans WHERE trace_id = s.trace_id AND experiment_id != ''
			          ORDER BY start_ns LIMIT 1), ''),
			COALESCE((SELECT item FROM spans WHERE trace_id = s.trace_id AND item != ''
			          ORDER BY start_ns LIMIT 1), '')
		FROM spans s,
			(SELECT name, service, kind FROM spans r
			 WHERE r.trace_id = ?1
			 ORDER BY (r.parent_id = '' OR NOT EXISTS
			           (SELECT 1 FROM spans p WHERE p.trace_id = r.trace_id AND p.span_id = r.parent_id)) DESC,
			          r.start_ns
			 LIMIT 1) root
		WHERE s.trace_id = ?1
		GROUP BY s.trace_id
		ON CONFLICT (trace_id) DO UPDATE SET
			name = excluded.name, service = excluded.service, root_kind = excluded.root_kind,
			start_ns = excluded.start_ns, end_ns = excluded.end_ns, status = excluded.status,
			span_count = excluded.span_count, llm_count = excluded.llm_count, tool_count = excluded.tool_count,
			tokens_in = excluded.tokens_in, tokens_out = excluded.tokens_out,
			model = excluded.model, session_id = excluded.session_id,
			cost = excluded.cost, unpriced = excluded.unpriced,
			experiment_id = excluded.experiment_id, item = excluded.item`,
		traceID, nowNs)
	return err
}

// ErrBadCursor is returned by ListTraces for a malformed cursor.
var ErrBadCursor = errors.New("bad cursor")

// TraceSummary is one row of the trace list.
type TraceSummary struct {
	TraceID   string  `json:"trace_id"`
	Name      string  `json:"name"`
	Service   string  `json:"service"`
	RootKind  string  `json:"root_kind"`
	StartNs   int64   `json:"start_ns"`
	EndNs     int64   `json:"end_ns"`
	Status    string  `json:"status"`
	SpanCount int     `json:"span_count"`
	LLMCount  int     `json:"llm_count"`
	ToolCount int     `json:"tool_count"`
	TokensIn  int64   `json:"tokens_in"`
	TokensOut int64   `json:"tokens_out"`
	Model     string  `json:"model"`
	SessionID string  `json:"session_id"`
	Cost      float64 `json:"cost"`
	// Unpriced counts spans with tokens but no known price.
	Unpriced     int    `json:"unpriced"`
	ExperimentID string `json:"experiment_id,omitempty"`
	// ExperimentName is filled by ListTraces and GetTrace only.
	ExperimentName string `json:"experiment_name,omitempty"`
	Item           string `json:"item,omitempty"`
}

// traceCols are the columns scanned by scanTrace.
const traceCols = `trace_id, name, service, root_kind, start_ns, end_ns, status, span_count,
	llm_count, tool_count, tokens_in, tokens_out, model, session_id, cost, unpriced, experiment_id, item`

// scanTrace scans traceCols, after the columns given in lead.
func scanTrace(sc interface{ Scan(...any) error }, t *TraceSummary, lead ...any) error {
	return sc.Scan(append(lead, &t.TraceID, &t.Name, &t.Service, &t.RootKind, &t.StartNs, &t.EndNs,
		&t.Status, &t.SpanCount, &t.LLMCount, &t.ToolCount, &t.TokensIn, &t.TokensOut,
		&t.Model, &t.SessionID, &t.Cost, &t.Unpriced, &t.ExperimentID, &t.Item)...)
}

// ListFilter selects traces for the list.
type ListFilter struct {
	Service string
	Status  string // "" or "error"
	// Tool keeps the traces that called this tool; with ToolFailed, where it failed.
	Tool       string
	ToolFailed bool
	// Score keeps the traces with a score that meets it.
	Score *ScoreFilter
	// ExperimentID keeps the traces of an experiment run; with Item, of one item.
	ExperimentID string
	Item         string
	// Query keeps the traces whose name, session or model contains it (case
	// ignored), or whose ID starts with it.
	Query string
	Limit int
	// Cursor continues after the last row of the previous page: "<start_ns>:<trace_id>".
	Cursor string
}

// ListTraces returns traces, newest first, and the cursor for the next page ("" if none).
func (s *Store) ListTraces(ctx context.Context, f ListFilter) ([]TraceSummary, string, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 50
	}
	var where []string
	var args []any
	if f.Service != "" {
		where = append(where, "service = ?")
		args = append(args, f.Service)
	}
	if f.Status == model.StatusError {
		where = append(where, "status = 'error'")
	}
	if f.Tool != "" {
		sub := "trace_id IN (SELECT trace_id FROM spans WHERE kind = 'tool' AND name = ?"
		if f.ToolFailed {
			sub += " AND status = 'error'"
		}
		where = append(where, sub+")")
		args = append(args, f.Tool)
	}
	if f.Score != nil {
		w, a := f.Score.where()
		where = append(where, w)
		args = append(args, a...)
	}
	if f.ExperimentID != "" {
		where = append(where, "experiment_id = ?")
		args = append(args, f.ExperimentID)
		if f.Item != "" {
			where = append(where, "item = ?")
			args = append(args, f.Item)
		}
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + escapeLike(q) + "%"
		where = append(where, `(name LIKE ? ESCAPE '\' OR session_id LIKE ? ESCAPE '\' OR model LIKE ? ESCAPE '\'
			OR trace_id LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like, escapeLike(strings.ToLower(q))+"%")
	}
	if f.Cursor != "" {
		ns, id, ok := strings.Cut(f.Cursor, ":")
		if !ok {
			return nil, "", ErrBadCursor
		}
		where = append(where, "(start_ns < ? OR (start_ns = ? AND trace_id < ?))")
		args = append(args, ns, ns, id)
	}
	q := `SELECT ` + traceCols + ` FROM traces`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY start_ns DESC, trace_id DESC LIMIT ?"
	args = append(args, f.Limit+1)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := []TraceSummary{}
	for rows.Next() {
		var t TraceSummary
		if err := scanTrace(rows, &t); err != nil {
			return nil, "", err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > f.Limit {
		out = out[:f.Limit]
		last := out[len(out)-1]
		next = fmt.Sprintf("%d:%s", last.StartNs, last.TraceID)
	}
	ptrs := make([]*TraceSummary, len(out))
	for i := range out {
		ptrs[i] = &out[i]
	}
	if err := s.fillExperimentNames(ctx, ptrs); err != nil {
		return nil, "", err
	}
	return out, next, nil
}

// fillExperimentNames sets the experiment name of traces in a run.
func (s *Store) fillExperimentNames(ctx context.Context, traces []*TraceSummary) error {
	var ids []string
	seen := map[string]bool{}
	for _, t := range traces {
		if t.ExperimentID != "" && !seen[t.ExperimentID] {
			seen[t.ExperimentID] = true
			ids = append(ids, t.ExperimentID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	in, args := inList(ids)
	rows, err := s.db.QueryContext(ctx, `SELECT id, name FROM experiments WHERE id IN `+in, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	names := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return err
		}
		names[id] = name
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, t := range traces {
		t.ExperimentName = names[t.ExperimentID]
	}
	return nil
}

// escapeLike escapes the LIKE wildcards of s, for ESCAPE '\'.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

// GetTrace returns a trace summary and all its spans with payloads, ordered by start time.
// It returns sql.ErrNoRows if the trace does not exist.
func (s *Store) GetTrace(ctx context.Context, traceID string) (*TraceSummary, []model.Span, error) {
	var t TraceSummary
	err := scanTrace(s.db.QueryRowContext(ctx, `SELECT `+traceCols+` FROM traces WHERE trace_id = ?`, traceID), &t)
	if err != nil {
		return nil, nil, err
	}
	if err := s.fillExperimentNames(ctx, []*TraceSummary{&t}); err != nil {
		return nil, nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT s.trace_id, s.span_id, s.parent_id, s.name, s.kind,
		s.service, s.model, s.start_ns, s.end_ns, s.status, s.status_message, s.tokens_in,
		s.tokens_out, s.session_id, s.cache_read, s.cache_write, s.cost, s.experiment_id, s.item, COALESCE(p.data, '{}')
		FROM spans s LEFT JOIN payloads p ON p.trace_id = s.trace_id AND p.span_id = s.span_id
		WHERE s.trace_id = ? ORDER BY s.start_ns, s.span_id`, traceID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	spans := []model.Span{}
	for rows.Next() {
		var sp model.Span
		var data string
		if err := rows.Scan(&sp.TraceID, &sp.SpanID, &sp.ParentID, &sp.Name, &sp.Kind, &sp.Service,
			&sp.Model, &sp.StartNs, &sp.EndNs, &sp.Status, &sp.StatusMessage, &sp.TokensIn,
			&sp.TokensOut, &sp.SessionID, &sp.CacheRead, &sp.CacheWrite, &sp.Cost, &sp.ExperimentID, &sp.Item, &data); err != nil {
			return nil, nil, err
		}
		if err := json.Unmarshal([]byte(data), &sp.Payload); err != nil {
			return nil, nil, fmt.Errorf("decode payload: %w", err)
		}
		spans = append(spans, sp)
	}
	return &t, spans, rows.Err()
}

// Service is a service name with its trace count.
type Service struct {
	Name   string `json:"name"`
	Traces int    `json:"traces"`
}

// ListServices returns all services, most traces first.
func (s *Store) ListServices(ctx context.Context) ([]Service, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT service, COUNT(*) FROM traces GROUP BY service ORDER BY COUNT(*) DESC, service`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Service{}
	for rows.Next() {
		var sv Service
		if err := rows.Scan(&sv.Name, &sv.Traces); err != nil {
			return nil, err
		}
		out = append(out, sv)
	}
	return out, rows.Err()
}
