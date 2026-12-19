package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// scoreSchema holds scores sent by the user's code (POST /v1/scores) and the
// per-name settings. A score has exactly one target: a trace, a span (target
// is its trace ID), an experiment or a session. Scores are not tied to rows of
// other tables: they may arrive before their trace.
const scoreSchema = `
CREATE TABLE IF NOT EXISTS scores (
	scope       TEXT NOT NULL,
	target      TEXT NOT NULL,
	span_id     TEXT NOT NULL DEFAULT '',
	name        TEXT NOT NULL,
	value       REAL,
	is_bool     INTEGER NOT NULL DEFAULT 0,
	label       TEXT NOT NULL DEFAULT '',
	explanation TEXT NOT NULL DEFAULT '',
	source      TEXT NOT NULL,
	created_at  INTEGER NOT NULL,
	updated_at  INTEGER NOT NULL,
	PRIMARY KEY (scope, target, span_id, name)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS scores_value ON scores (name, value);
CREATE INDEX IF NOT EXISTS scores_label ON scores (name, label);

CREATE TABLE IF NOT EXISTS score_names (
	name      TEXT PRIMARY KEY,
	direction TEXT NOT NULL
) WITHOUT ROWID;
`

// Score scopes.
const (
	ScopeTrace      = "trace"
	ScopeSpan       = "span"
	ScopeExperiment = "experiment"
	ScopeSession    = "session"
)

// Score directions: which way is better, for coloring changes.
const (
	DirectionHigher = "higher"
	DirectionLower  = "lower"
	DirectionNone   = "none"
)

// ScoreWrite is one validated score to store.
type ScoreWrite struct {
	Scope  string
	Target string // trace ID for trace and span scores
	SpanID string // only for span scores
	Name   string
	// Value is nil when the score has only a label; IsBool says it holds 1 or 0.
	Value       *float64
	IsBool      bool
	Label       string
	Explanation string
	Source      string
}

// Score is a stored score as the API returns it. Value is a number, a
// boolean, or absent.
type Score struct {
	Scope       string `json:"scope"`
	SpanID      string `json:"span_id,omitempty"`
	Name        string `json:"name"`
	Value       any    `json:"value,omitempty"`
	Label       string `json:"label,omitempty"`
	Explanation string `json:"explanation,omitempty"`
	Source      string `json:"source"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

// KindConflictError is returned by PutScores when a score's value is a number
// where its name holds booleans, or the reverse.
type KindConflictError struct {
	Index int
	Name  string
	Bool  bool // the kind the name already holds
}

func (e *KindConflictError) Error() string {
	have, got := "numbers", "a boolean"
	if e.Bool {
		have, got = "booleans", "a number"
	}
	return fmt.Sprintf("score %q holds %s, got %s", e.Name, have, got)
}

// PutScores stores scores, replacing those with the same target and name, in
// one transaction: all are stored or none. The first value stored under a
// name sets its kind (number or boolean) until no value of that name is left.
func (s *Store) PutScores(ctx context.Context, scores []ScoreWrite, nowNs int64) (err error) {
	// BEGIN IMMEDIATE takes the write lock before the kind check, waiting for
	// other writers (the span writer, API key updates) up to the busy timeout.
	// A deferred transaction would read first, then fail with SQLITE_BUSY
	// when another write commits before its own; and two first scores of a
	// name could both pass the check. writeMu queues it with the span writer.
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer tx.Close()
	if _, err := tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() {
		if err != nil {
			tx.ExecContext(context.Background(), "ROLLBACK")
		}
	}()

	kinds := map[string]bool{} // name -> holds booleans, for names seen in this batch
	for i, sc := range scores {
		if sc.Value == nil {
			continue
		}
		isBool, known := kinds[sc.Name]
		if !known {
			// Any other score of the name with a value; the one being replaced does not count.
			err := tx.QueryRowContext(ctx, `SELECT is_bool FROM scores WHERE name = ? AND value IS NOT NULL
				AND NOT (scope = ? AND target = ? AND span_id = ?) LIMIT 1`,
				sc.Name, sc.Scope, sc.Target, sc.SpanID).Scan(&isBool)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				isBool, known = sc.IsBool, true
			case err != nil:
				return err
			default:
				known = true
			}
			kinds[sc.Name] = isBool
		}
		if isBool != sc.IsBool {
			return &KindConflictError{Index: i, Name: sc.Name, Bool: isBool}
		}
	}

	stmt, err := tx.PrepareContext(ctx, `INSERT INTO scores
		(scope, target, span_id, name, value, is_bool, label, explanation, source, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT (scope, target, span_id, name) DO UPDATE SET
			value = excluded.value, is_bool = excluded.is_bool, label = excluded.label,
			explanation = excluded.explanation, source = excluded.source, updated_at = excluded.updated_at`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, sc := range scores {
		if _, err := stmt.ExecContext(ctx, sc.Scope, sc.Target, sc.SpanID, sc.Name, sc.Value, sc.IsBool,
			sc.Label, sc.Explanation, sc.Source, nowNs, nowNs); err != nil {
			return fmt.Errorf("insert score: %w", err)
		}
	}
	_, err = tx.ExecContext(ctx, "COMMIT")
	return err
}

// DeleteScore deletes one score. It returns false if there was none.
func (s *Store) DeleteScore(ctx context.Context, scope, target, spanID, name string) (bool, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM scores WHERE scope = ? AND target = ? AND span_id = ? AND name = ?`,
		scope, target, spanID, name)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

const scoreCols = `scope, span_id, name, value, is_bool, label, explanation, source, created_at, updated_at`

// scanScore scans scoreCols, after the columns given in lead.
func scanScore(sc interface{ Scan(...any) error }, lead ...any) (Score, error) {
	var out Score
	var value sql.NullFloat64
	var isBool bool
	err := sc.Scan(append(lead, &out.Scope, &out.SpanID, &out.Name, &value, &isBool, &out.Label, &out.Explanation,
		&out.Source, &out.CreatedAt, &out.UpdatedAt)...)
	if value.Valid {
		if isBool {
			out.Value = value.Float64 != 0
		} else {
			out.Value = value.Float64
		}
	}
	return out, err
}

// TraceScores returns the scores of a trace and of its spans, trace scores first.
func (s *Store) TraceScores(ctx context.Context, traceID string) ([]Score, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+scoreCols+` FROM scores
		WHERE scope IN ('trace', 'span') AND target = ? ORDER BY span_id, name`, traceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Score{}
	for rows.Next() {
		sc, err := scanScore(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

// ScoreFilter keeps the traces with a score of that name, on the trace or one
// of its spans, that meets the condition. Op "" only asks for the score.
type ScoreFilter struct {
	Name string
	Op   string // "", "lt", "lte", "gt", "gte", "eq" on numbers; "is" on booleans; "label"
	// Number is the operand of number ops, Bool of "is", Label of "label".
	Number float64
	Bool   bool
	Label  string
}

var scoreOps = map[string]string{"lt": "<", "lte": "<=", "gt": ">", "gte": ">=", "eq": "="}

// where returns the condition on traces for f.
func (f ScoreFilter) where() (string, []any) {
	q := "trace_id IN (SELECT target FROM scores WHERE scope IN ('trace', 'span') AND name = ?"
	args := []any{f.Name}
	switch {
	case scoreOps[f.Op] != "":
		q += " AND is_bool = 0 AND value " + scoreOps[f.Op] + " ?"
		args = append(args, f.Number)
	case f.Op == "is":
		v := 0.0
		if f.Bool {
			v = 1
		}
		q += " AND is_bool = 1 AND value = ?"
		args = append(args, v)
	case f.Op == "label":
		q += " AND label = ?"
		args = append(args, f.Label)
	}
	return q + ")", args
}

// ScoreDirections returns the directions set by users; other names are DirectionHigher.
func (s *Store) ScoreDirections(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, direction FROM score_names`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var n, d string
		if err := rows.Scan(&n, &d); err != nil {
			return nil, err
		}
		out[n] = d
	}
	return out, rows.Err()
}

// SetScoreDirection sets which way is better for a score name.
func (s *Store) SetScoreDirection(ctx context.Context, name, direction string) error {
	if direction == DirectionHigher {
		_, err := s.db.ExecContext(ctx, `DELETE FROM score_names WHERE name = ?`, name)
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO score_names (name, direction) VALUES (?, ?)
		ON CONFLICT (name) DO UPDATE SET direction = excluded.direction`, name, direction)
	return err
}

// ScoreSummary describes the scores of one name in a window.
type ScoreSummary struct {
	Name      string `json:"name"`
	Direction string `json:"direction"`
	Count     int64  `json:"count"`
	// Values counts the scores with a value; Avg is their average (the share
	// of true for booleans). Avg is nil without values.
	Values int64    `json:"values"`
	IsBool bool     `json:"is_bool"`
	Avg    *float64 `json:"avg"`
	// Labels are the most frequent labels, then OtherLabels for the rest.
	Labels      []LabelCount `json:"labels"`
	OtherLabels int64        `json:"other_labels"`
	// Previous is the window of the same length just before.
	Previous struct {
		Count int64    `json:"count"`
		Avg   *float64 `json:"avg"`
	} `json:"previous"`
}

// LabelCount is how many scores have a label.
type LabelCount struct {
	Label string `json:"label"`
	Count int64  `json:"count"`
}

// MaxLabels is how many labels a summary lists before "other".
const MaxLabels = 10

// MaxScoreNames is how many score names the Scores page lists.
const MaxScoreNames = 200

// scoreWindow joins trace and span scores to their trace in f's window.
// Scores whose trace has not arrived are left out.
func scoreWindow(service string, from, to int64) (string, []any) {
	w, args := window(service, from, to)
	return `FROM scores sc JOIN traces t ON t.trace_id = sc.target
		WHERE sc.scope IN ('trace', 'span') AND ` + w, args
}

// ScoreSummaries summarizes every score name of trace and span scores in the
// window, most scored first.
func (s *Store) ScoreSummaries(ctx context.Context, f StatsFilter) ([]ScoreSummary, error) {
	return s.scoreSummaries(ctx, f, "")
}

func (s *Store) scoreSummaries(ctx context.Context, f StatsFilter, name string) ([]ScoreSummary, error) {
	from, args := scoreWindow(f.Service, f.FromNs, f.ToNs)
	if name != "" {
		from += " AND sc.name = ?"
		args = append(args, name)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT sc.name, COUNT(*), COUNT(sc.value), MAX(sc.is_bool), AVG(sc.value)
		`+from+` GROUP BY sc.name ORDER BY 2 DESC, sc.name LIMIT ?`, append(args, MaxScoreNames)...)
	if err != nil {
		return nil, err
	}
	out := []ScoreSummary{}
	index := map[string]int{}
	for rows.Next() {
		var v ScoreSummary
		var avg sql.NullFloat64
		if err := rows.Scan(&v.Name, &v.Count, &v.Values, &v.IsBool, &avg); err != nil {
			rows.Close()
			return nil, err
		}
		if avg.Valid {
			v.Avg = &avg.Float64
		}
		v.Labels = []LabelCount{}
		v.Direction = DirectionHigher
		index[v.Name] = len(out)
		out = append(out, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}

	// Labels, most frequent first; past MaxLabels they count as other.
	rows, err = s.db.QueryContext(ctx, `SELECT sc.name, sc.label, COUNT(*) `+from+` AND sc.label != ''
		GROUP BY sc.name, sc.label ORDER BY sc.name, 3 DESC, sc.label`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var n string
		var lc LabelCount
		if err := rows.Scan(&n, &lc.Label, &lc.Count); err != nil {
			rows.Close()
			return nil, err
		}
		i, ok := index[n]
		if !ok {
			continue
		}
		if len(out[i].Labels) < MaxLabels {
			out[i].Labels = append(out[i].Labels, lc)
		} else {
			out[i].OtherLabels += lc.Count
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	prevFrom, prevArgs := scoreWindow(f.Service, 2*f.FromNs-f.ToNs, f.FromNs)
	if name != "" {
		prevFrom += " AND sc.name = ?"
		prevArgs = append(prevArgs, name)
	}
	rows, err = s.db.QueryContext(ctx, `SELECT sc.name, COUNT(*), AVG(sc.value) `+prevFrom+` GROUP BY sc.name`, prevArgs...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var n string
		var c int64
		var avg sql.NullFloat64
		if err := rows.Scan(&n, &c, &avg); err != nil {
			rows.Close()
			return nil, err
		}
		if i, ok := index[n]; ok {
			out[i].Previous.Count = c
			if avg.Valid {
				a := avg.Float64
				out[i].Previous.Avg = &a
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	dirs, err := s.ScoreDirections(ctx)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if d, ok := dirs[out[i].Name]; ok {
			out[i].Direction = d
		}
	}
	return out, nil
}

// HasScores reports whether any trace or span score exists on a stored trace
// of the project ("" for all), whatever its time.
func (s *Store) HasScores(ctx context.Context, service string) (bool, error) {
	q := `SELECT EXISTS (SELECT 1 FROM scores sc JOIN traces t ON t.trace_id = sc.target
		WHERE sc.scope IN ('trace', 'span')`
	args := []any{}
	if service != "" {
		q += " AND t.service = ?"
		args = append(args, service)
	}
	var ok bool
	err := s.db.QueryRowContext(ctx, q+")", args...).Scan(&ok)
	return ok, err
}

// ScoreBucket is one point of a score's series; T is its start.
type ScoreBucket struct {
	T      int64    `json:"t"`
	Count  int64    `json:"count"`
	Values int64    `json:"values"`
	Avg    *float64 `json:"avg"`
	// Labels counts the summary's top labels in this bucket; Other the rest.
	Labels map[string]int64 `json:"labels"`
	Other  int64            `json:"other"`
}

// ScoreDetail is one score name over a window.
type ScoreDetail struct {
	ScoreSummary
	// P10 is the 10th percentile of number values (nearest rank): the lowest
	// 10% are at most this. Nil for booleans and labels.
	P10    *float64      `json:"p10"`
	Series []ScoreBucket `json:"series"`
}

// ErrNoScores is returned by GetScoreDetail when the name has no score in the window.
var ErrNoScores = errors.New("no scores")

// GetScoreDetail summarizes one score name and its series in the window.
func (s *Store) GetScoreDetail(ctx context.Context, f StatsFilter, name string) (*ScoreDetail, error) {
	if f.BucketNs <= 0 || f.ToNs <= f.FromNs {
		return nil, fmt.Errorf("bad window")
	}
	sums, err := s.scoreSummaries(ctx, f, name)
	if err != nil {
		return nil, err
	}
	if len(sums) == 0 {
		return nil, ErrNoScores
	}
	d := &ScoreDetail{ScoreSummary: sums[0]}
	n := (f.ToNs - f.FromNs + f.BucketNs - 1) / f.BucketNs
	if n > 1000 {
		return nil, fmt.Errorf("too many buckets")
	}
	d.Series = make([]ScoreBucket, n)
	for i := range d.Series {
		d.Series[i].T = f.FromNs + int64(i)*f.BucketNs
		d.Series[i].Labels = map[string]int64{}
	}
	top := map[string]bool{}
	for _, l := range d.Labels {
		top[l.Label] = true
	}

	from, args := scoreWindow(f.Service, f.FromNs, f.ToNs)
	from += " AND sc.name = ?"
	args = append(args, name)
	if !d.IsBool && d.Values > 0 {
		var p10 float64
		rank := (d.Values*10+99)/100 - 1
		if err := s.db.QueryRowContext(ctx, `SELECT sc.value `+from+` AND sc.value IS NOT NULL
			ORDER BY sc.value LIMIT 1 OFFSET ?`, append(append([]any{}, args...), rank)...).Scan(&p10); err != nil {
			return nil, err
		}
		d.P10 = &p10
	}
	bucketArgs := append([]any{f.FromNs, f.BucketNs}, args...)
	rows, err := s.db.QueryContext(ctx, `SELECT (t.start_ns - ?) / ? AS b, COUNT(*), COUNT(sc.value), AVG(sc.value)
		`+from+` GROUP BY b`, bucketArgs...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var b, c, v int64
		var avg sql.NullFloat64
		if err := rows.Scan(&b, &c, &v, &avg); err != nil {
			rows.Close()
			return nil, err
		}
		if b >= 0 && b < n {
			d.Series[b].Count, d.Series[b].Values = c, v
			if avg.Valid {
				a := avg.Float64
				d.Series[b].Avg = &a
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = s.db.QueryContext(ctx, `SELECT (t.start_ns - ?) / ? AS b, sc.label, COUNT(*)
		`+from+` AND sc.label != '' GROUP BY b, sc.label`, bucketArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b, c int64
		var label string
		if err := rows.Scan(&b, &label, &c); err != nil {
			return nil, err
		}
		if b < 0 || b >= n {
			continue
		}
		if top[label] {
			d.Series[b].Labels[label] = c
		} else {
			d.Series[b].Other += c
		}
	}
	return d, rows.Err()
}

// ValidScoreName reports whether name is 1–64 letters, digits, '_', '-' or '.'.
func ValidScoreName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	return strings.IndexFunc(name, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.')
	}) < 0
}
