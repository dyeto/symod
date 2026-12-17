package store

import (
	"context"
	"fmt"
	"strings"
)

// StatsFilter selects the window of the dashboard. A trace (and every token
// and cost of its spans) counts in the window its trace started in, so all
// numbers of one window agree with each other and with the trace list.
type StatsFilter struct {
	Service  string
	FromNs   int64 // inclusive
	ToNs     int64 // exclusive
	BucketNs int64 // width of one point of the series
}

// StatsTotals are the headline numbers of a window.
type StatsTotals struct {
	Traces    int64   `json:"traces"`
	Errors    int64   `json:"errors"`
	LLMCalls  int64   `json:"llm_calls"`
	TokensIn  int64   `json:"tokens_in"`
	TokensOut int64   `json:"tokens_out"`
	CacheRead int64   `json:"cache_read"`
	Cost      float64 `json:"cost"`
	// Unpriced counts spans with tokens but no known price: Cost leaves them out.
	Unpriced int64 `json:"unpriced"`
	P50Ns    int64 `json:"p50_ns"`
	P95Ns    int64 `json:"p95_ns"`
}

// StatsBucket is one point of the time series; T is its start.
type StatsBucket struct {
	T         int64   `json:"t"`
	Traces    int64   `json:"traces"`
	Errors    int64   `json:"errors"`
	TokensIn  int64   `json:"tokens_in"`
	TokensOut int64   `json:"tokens_out"`
	Cost      float64 `json:"cost"`
}

// ModelStats is usage per model. Model is "" for spans with tokens but no model name.
type ModelStats struct {
	Model     string  `json:"model"`
	Calls     int64   `json:"calls"`
	TokensIn  int64   `json:"tokens_in"`
	TokensOut int64   `json:"tokens_out"`
	Cost      float64 `json:"cost"`
	Unpriced  int64   `json:"unpriced"`
}

// ServiceStats is usage per project.
type ServiceStats struct {
	Service   string  `json:"service"`
	Traces    int64   `json:"traces"`
	Errors    int64   `json:"errors"`
	TokensIn  int64   `json:"tokens_in"`
	TokensOut int64   `json:"tokens_out"`
	Cost      float64 `json:"cost"`
}

// ToolStats is the calls of one tool. Durations are of the tool spans.
type ToolStats struct {
	Name   string `json:"name"`
	Calls  int64  `json:"calls"`
	Errors int64  `json:"errors"`
	// Traces that called the tool, and those where it failed at least once.
	Traces       int64 `json:"traces"`
	FailedTraces int64 `json:"failed_traces"`
	AvgNs        int64 `json:"avg_ns"`
	P95Ns        int64 `json:"p95_ns"`
}

// MaxTools is how many tools the dashboard lists, the most called first.
const MaxTools = 50

// Stats is everything the dashboard shows for one window.
type Stats struct {
	Totals    StatsTotals    `json:"totals"`
	Previous  StatsTotals    `json:"previous"` // the window of the same length just before
	Series    []StatsBucket  `json:"series"`
	Models    []ModelStats   `json:"models"`
	Services  []ServiceStats `json:"services"`
	Tools     []ToolStats    `json:"tools"`
	TopTraces []TraceSummary `json:"top_traces"` // most expensive first
}

// window builds the WHERE clause on traces t for [from, to) and service.
func window(service string, from, to int64) (string, []any) {
	where := []string{"t.start_ns >= ?", "t.start_ns < ?"}
	args := []any{from, to}
	if service != "" {
		where = append(where, "t.service = ?")
		args = append(args, service)
	}
	return strings.Join(where, " AND "), args
}

// tokenSpans selects the spans that carry usage.
const tokenSpans = "(s.tokens_in + s.tokens_out > 0 OR s.cost IS NOT NULL)"

// GetStats computes the dashboard for f.
func (s *Store) GetStats(ctx context.Context, f StatsFilter) (*Stats, error) {
	if f.BucketNs <= 0 || f.ToNs <= f.FromNs {
		return nil, fmt.Errorf("bad window")
	}
	out := &Stats{Series: []StatsBucket{}, Models: []ModelStats{}, Services: []ServiceStats{}, Tools: []ToolStats{}, TopTraces: []TraceSummary{}}
	var err error
	if out.Totals, err = s.totals(ctx, f.Service, f.FromNs, f.ToNs); err != nil {
		return nil, err
	}
	if out.Previous, err = s.totals(ctx, f.Service, 2*f.FromNs-f.ToNs, f.FromNs); err != nil {
		return nil, err
	}
	if out.Series, err = s.series(ctx, f); err != nil {
		return nil, err
	}
	if out.Models, err = s.models(ctx, f); err != nil {
		return nil, err
	}
	if out.Services, err = s.services(ctx, f); err != nil {
		return nil, err
	}
	if out.Tools, err = s.tools(ctx, f); err != nil {
		return nil, err
	}
	if out.TopTraces, err = s.topTraces(ctx, f); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) totals(ctx context.Context, service string, from, to int64) (StatsTotals, error) {
	var t StatsTotals
	w, args := window(service, from, to)
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(t.status = 'error'), 0)
		FROM traces t WHERE `+w, args...).Scan(&t.Traces, &t.Errors); err != nil {
		return t, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(s.kind = 'llm'), 0),
		COALESCE(SUM(s.tokens_in), 0), COALESCE(SUM(s.tokens_out), 0), COALESCE(SUM(s.cache_read), 0),
		COALESCE(SUM(s.cost), 0), COALESCE(SUM(s.tokens_in + s.tokens_out > 0 AND s.cost IS NULL), 0)
		FROM traces t JOIN spans s ON s.trace_id = t.trace_id WHERE `+w, args...).Scan(
		&t.LLMCalls, &t.TokensIn, &t.TokensOut, &t.CacheRead, &t.Cost, &t.Unpriced); err != nil {
		return t, err
	}
	if t.Traces > 0 {
		var err error
		if t.P50Ns, err = s.durationAt(ctx, w, args, (t.Traces-1)/2); err != nil {
			return t, err
		}
		if t.P95Ns, err = s.durationAt(ctx, w, args, p95Rank(t.Traces)); err != nil {
			return t, err
		}
	}
	return t, nil
}

// p95Rank is the rank (0 = fastest) of the 95th percentile of n durations,
// by the nearest-rank method: 95% of them are at most that long.
func p95Rank(n int64) int64 { return (n*95+99)/100 - 1 }

// durationAt returns the trace duration at rank offset (0 = fastest).
func (s *Store) durationAt(ctx context.Context, w string, args []any, offset int64) (int64, error) {
	var d int64
	err := s.db.QueryRowContext(ctx, `SELECT t.end_ns - t.start_ns AS d FROM traces t WHERE `+w+
		` ORDER BY d LIMIT 1 OFFSET ?`, append(append([]any{}, args...), offset)...).Scan(&d)
	return d, err
}

func (s *Store) series(ctx context.Context, f StatsFilter) ([]StatsBucket, error) {
	n := (f.ToNs - f.FromNs + f.BucketNs - 1) / f.BucketNs
	if n > 1000 {
		return nil, fmt.Errorf("too many buckets")
	}
	out := make([]StatsBucket, n)
	for i := range out {
		out[i].T = f.FromNs + int64(i)*f.BucketNs
	}
	w, args := window(f.Service, f.FromNs, f.ToNs)
	bucketArgs := append([]any{f.FromNs, f.BucketNs}, args...)

	rows, err := s.db.QueryContext(ctx, `SELECT (t.start_ns - ?) / ? AS b, COUNT(*), SUM(t.status = 'error')
		FROM traces t WHERE `+w+` GROUP BY b`, bucketArgs...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var b, traces, errs int64
		if err := rows.Scan(&b, &traces, &errs); err != nil {
			rows.Close()
			return nil, err
		}
		if b >= 0 && b < n {
			out[b].Traces, out[b].Errors = traces, errs
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = s.db.QueryContext(ctx, `SELECT (t.start_ns - ?) / ? AS b, SUM(s.tokens_in), SUM(s.tokens_out),
		COALESCE(SUM(s.cost), 0)
		FROM traces t JOIN spans s ON s.trace_id = t.trace_id WHERE `+w+` AND `+tokenSpans+` GROUP BY b`, bucketArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b, in, outTok int64
		var cost float64
		if err := rows.Scan(&b, &in, &outTok, &cost); err != nil {
			return nil, err
		}
		if b >= 0 && b < n {
			out[b].TokensIn, out[b].TokensOut, out[b].Cost = in, outTok, cost
		}
	}
	return out, rows.Err()
}

func (s *Store) models(ctx context.Context, f StatsFilter) ([]ModelStats, error) {
	w, args := window(f.Service, f.FromNs, f.ToNs)
	rows, err := s.db.QueryContext(ctx, `SELECT s.model, COUNT(*), SUM(s.tokens_in), SUM(s.tokens_out),
		COALESCE(SUM(s.cost), 0), SUM(s.tokens_in + s.tokens_out > 0 AND s.cost IS NULL)
		FROM traces t JOIN spans s ON s.trace_id = t.trace_id WHERE `+w+` AND `+tokenSpans+`
		GROUP BY s.model ORDER BY 5 DESC, SUM(s.tokens_in + s.tokens_out) DESC, s.model`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ModelStats{}
	for rows.Next() {
		var m ModelStats
		if err := rows.Scan(&m.Model, &m.Calls, &m.TokensIn, &m.TokensOut, &m.Cost, &m.Unpriced); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) services(ctx context.Context, f StatsFilter) ([]ServiceStats, error) {
	w, args := window(f.Service, f.FromNs, f.ToNs)
	rows, err := s.db.QueryContext(ctx, `SELECT t.service, COUNT(*), SUM(t.status = 'error'),
		SUM(t.tokens_in), SUM(t.tokens_out), SUM(t.cost)
		FROM traces t WHERE `+w+` GROUP BY t.service ORDER BY 6 DESC, 2 DESC, t.service`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ServiceStats{}
	for rows.Next() {
		var v ServiceStats
		if err := rows.Scan(&v.Service, &v.Traces, &v.Errors, &v.TokensIn, &v.TokensOut, &v.Cost); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) tools(ctx context.Context, f StatsFilter) ([]ToolStats, error) {
	w, args := window(f.Service, f.FromNs, f.ToNs)
	// SQLite has no percentile function: the p95 is read at its rank, as for traces.
	rows, err := s.db.QueryContext(ctx, `WITH c AS (
			SELECT s.name, s.trace_id, s.status = 'error' AS failed, s.end_ns - s.start_ns AS d,
				ROW_NUMBER() OVER (PARTITION BY s.name ORDER BY s.end_ns - s.start_ns) - 1 AS rank,
				COUNT(*) OVER (PARTITION BY s.name) AS n
			FROM traces t JOIN spans s ON s.trace_id = t.trace_id
			WHERE `+w+` AND s.kind = 'tool')
		SELECT name, COUNT(*), SUM(failed), COUNT(DISTINCT trace_id),
			COUNT(DISTINCT CASE WHEN failed THEN trace_id END), CAST(AVG(d) AS INTEGER),
			MAX(CASE WHEN rank = (n * 95 + 99) / 100 - 1 THEN d END)
		FROM c GROUP BY name ORDER BY 2 DESC, name LIMIT ?`, append(args, MaxTools)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ToolStats{}
	for rows.Next() {
		var v ToolStats
		if err := rows.Scan(&v.Name, &v.Calls, &v.Errors, &v.Traces, &v.FailedTraces, &v.AvgNs, &v.P95Ns); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) topTraces(ctx context.Context, f StatsFilter) ([]TraceSummary, error) {
	w, args := window(f.Service, f.FromNs, f.ToNs)
	rows, err := s.db.QueryContext(ctx, `SELECT t.trace_id, t.name, t.service, t.root_kind, t.start_ns, t.end_ns,
		t.status, t.span_count, t.llm_count, t.tool_count, t.tokens_in, t.tokens_out, t.model, t.session_id,
		t.cost, t.unpriced
		FROM traces t WHERE `+w+` AND t.cost > 0 ORDER BY t.cost DESC, t.start_ns DESC LIMIT 5`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TraceSummary{}
	for rows.Next() {
		var t TraceSummary
		if err := rows.Scan(&t.TraceID, &t.Name, &t.Service, &t.RootKind, &t.StartNs, &t.EndNs,
			&t.Status, &t.SpanCount, &t.LLMCount, &t.ToolCount, &t.TokensIn, &t.TokensOut,
			&t.Model, &t.SessionID, &t.Cost, &t.Unpriced); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// CostFunc prices one span's usage; ok is false when the model has no price.
type CostFunc func(model string, in, out, cacheRead, cacheWrite int64) (cost float64, ok bool)

// Reprice fills the cost of spans that have tokens but no cost yet, with
// price, and refreshes the totals of their traces. It runs at startup, so
// spans stored before their model had a price (or before symod computed
// costs) get one once the price is known.
func (s *Store) Reprice(ctx context.Context, price CostFunc) (int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT trace_id, span_id, model, tokens_in, tokens_out, cache_read, cache_write
		FROM spans WHERE cost IS NULL AND model != '' AND tokens_in + tokens_out > 0`)
	if err != nil {
		return 0, err
	}
	type upd struct {
		trace, span string
		cost        float64
	}
	var updates []upd
	for rows.Next() {
		var u upd
		var m string
		var in, out, cr, cw int64
		if err := rows.Scan(&u.trace, &u.span, &m, &in, &out, &cr, &cw); err != nil {
			rows.Close()
			return 0, err
		}
		if c, ok := price(m, in, out, cr, cw); ok {
			u.cost = c
			updates = append(updates, u)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(updates) == 0 {
		return 0, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	traces := map[string]bool{}
	for _, u := range updates {
		if _, err := tx.ExecContext(ctx, `UPDATE spans SET cost = ? WHERE trace_id = ? AND span_id = ?`,
			u.cost, u.trace, u.span); err != nil {
			return 0, err
		}
		traces[u.trace] = true
	}
	for id := range traces {
		if _, err := tx.ExecContext(ctx, `UPDATE traces SET
			cost = (SELECT COALESCE(SUM(cost), 0) FROM spans WHERE trace_id = ?1),
			unpriced = (SELECT COUNT(*) FROM spans WHERE trace_id = ?1 AND tokens_in + tokens_out > 0 AND cost IS NULL)
			WHERE trace_id = ?1`, id); err != nil {
			return 0, err
		}
	}
	return len(updates), tx.Commit()
}
