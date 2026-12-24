package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ExperimentSummary is one experiment run (a row of experiments) with its
// traces added up. Cost, tokens and errors count every trace, retries
// included; scores count the latest trace of each item.
type ExperimentSummary struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Service is the run's project.
	Service string `json:"service"`
	// Metadata is the JSON object sent with PUT /v1/experiments, if any.
	Metadata json.RawMessage `json:"metadata,omitempty"`
	// CreatedNs is when the run was created (by PUT or its first span);
	// EndedNs when PUT marked it ended, nil otherwise. The list is ordered by
	// CreatedNs.
	CreatedNs int64  `json:"created_ns"`
	EndedNs   *int64 `json:"ended_ns"`
	// FirstNs and LastNs are when the first and the latest trace started;
	// EndNs when the last one ended. 0 without traces.
	FirstNs   int64   `json:"first_ns"`
	LastNs    int64   `json:"last_ns"`
	EndNs     int64   `json:"end_ns"`
	Traces    int64   `json:"traces"`
	Items     int64   `json:"items"`
	Errors    int64   `json:"errors"`
	TokensIn  int64   `json:"tokens_in"`
	TokensOut int64   `json:"tokens_out"`
	Cost      float64 `json:"cost"`
	Unpriced  int64   `json:"unpriced"`
	// P50Ns and P95Ns are trace durations, every trace counted.
	P50Ns int64 `json:"p50_ns"`
	P95Ns int64 `json:"p95_ns"`
	// Scores are the experiment's own scores (sent with "experiment_id" as target).
	Scores []Score `json:"scores"`
	// ItemScores sums up the trace scores of each item's latest trace, by name.
	ItemScores []ItemScoreSummary `json:"item_scores"`
}

// ItemScoreSummary sums up the item scores of one name in an experiment.
type ItemScoreSummary struct {
	Name      string `json:"name"`
	Direction string `json:"direction"`
	Count     int64  `json:"count"`
	// Values counts the scores with a value; Avg is their average (the share
	// of true for booleans), nil without values.
	Values      int64        `json:"values"`
	IsBool      bool         `json:"is_bool"`
	Avg         *float64     `json:"avg"`
	Labels      []LabelCount `json:"labels"`
	OtherLabels int64        `json:"other_labels"`
}

// experimentFrom selects runs with their traces added up; callers add a
// WHERE on e and end with GROUP BY e.id.
const experimentFrom = `SELECT e.id, e.name, e.service, e.metadata, e.created_at, e.ended_at,
	COALESCE(MIN(t.start_ns), 0), COALESCE(MAX(t.start_ns), 0), COALESCE(MAX(t.end_ns), 0), COUNT(t.trace_id),
	COUNT(DISTINCT NULLIF(t.item, '')), COALESCE(SUM(t.status = 'error'), 0), COALESCE(SUM(t.tokens_in), 0),
	COALESCE(SUM(t.tokens_out), 0), COALESCE(SUM(t.cost), 0), COALESCE(SUM(t.unpriced), 0)
	FROM experiments e LEFT JOIN traces t ON t.experiment_id = e.id`

func scanExperiment(sc interface{ Scan(...any) error }) (ExperimentSummary, error) {
	var e ExperimentSummary
	var meta string
	var ended sql.NullInt64
	err := sc.Scan(&e.ID, &e.Name, &e.Service, &meta, &e.CreatedNs, &ended, &e.FirstNs, &e.LastNs, &e.EndNs,
		&e.Traces, &e.Items, &e.Errors, &e.TokensIn, &e.TokensOut, &e.Cost, &e.Unpriced)
	if meta != "" {
		e.Metadata = json.RawMessage(meta)
	}
	if ended.Valid {
		e.EndedNs = &ended.Int64
	}
	e.Scores, e.ItemScores = []Score{}, []ItemScoreSummary{}
	return e, err
}

// ExperimentFilter selects experiments for the list.
type ExperimentFilter struct {
	Service string
	// Name keeps the runs of one experiment name.
	Name  string
	Limit int
	// Cursor continues after the last row of the previous page: "<created_ns>:<id>".
	Cursor string
}

// ListExperiments returns experiment runs, most recently created first, and
// the cursor for the next page ("" if none).
func (s *Store) ListExperiments(ctx context.Context, f ExperimentFilter) ([]ExperimentSummary, string, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	var where []string
	var args []any
	if f.Service != "" {
		where = append(where, "e.service = ?")
		args = append(args, f.Service)
	}
	if f.Name != "" {
		where = append(where, "e.name = ?")
		args = append(args, f.Name)
	}
	if f.Cursor != "" {
		v, id, ok := strings.Cut(f.Cursor, ":")
		ns, err := strconv.ParseInt(v, 10, 64) // bound as an integer, as in ListSessions
		if !ok || err != nil {
			return nil, "", ErrBadCursor
		}
		where = append(where, "(e.created_at < ? OR (e.created_at = ? AND e.id < ?))")
		args = append(args, ns, ns, id)
	}
	q := experimentFrom
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " GROUP BY e.id ORDER BY e.created_at DESC, e.id DESC LIMIT ?"
	args = append(args, f.Limit+1)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, "", err
	}
	out := []ExperimentSummary{}
	for rows.Next() {
		e, err := scanExperiment(rows)
		if err != nil {
			rows.Close()
			return nil, "", err
		}
		out = append(out, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > f.Limit {
		out = out[:f.Limit]
		last := out[len(out)-1]
		next = fmt.Sprintf("%d:%s", last.CreatedNs, last.ID)
	}
	if err := s.fillExperiments(ctx, out); err != nil {
		return nil, "", err
	}
	return out, next, nil
}

// inList returns "(?,?,…)" and the values as arguments.
func inList(values []string) (string, []any) {
	args := make([]any, len(values))
	for i, n := range values {
		args[i] = n
	}
	return "(" + strings.TrimSuffix(strings.Repeat("?,", len(values)), ",") + ")", args
}

// latestItems selects, for the given runs, the latest trace of each item:
// (experiment_id, item, trace_id, runs). Its arguments are the IDs.
func latestItems(ids []string) (string, []any) {
	in, args := inList(ids)
	q := `SELECT experiment_id, item, trace_id, runs FROM (
		SELECT experiment_id, item, trace_id,
			ROW_NUMBER() OVER (PARTITION BY experiment_id, item ORDER BY start_ns DESC, trace_id DESC) AS rn,
			COUNT(*) OVER (PARTITION BY experiment_id, item) AS runs
		FROM traces WHERE item != '' AND experiment_id IN ` + in
	return q + `) WHERE rn = 1`, args
}

// fillExperiments adds durations, the experiment scores and the item score
// summaries to experiment runs.
func (s *Store) fillExperiments(ctx context.Context, exps []ExperimentSummary) error {
	if len(exps) == 0 {
		return nil
	}
	ids := make([]string, len(exps))
	byID := map[string]*ExperimentSummary{}
	for i := range exps {
		ids[i] = exps[i].ID
		byID[exps[i].ID] = &exps[i]
	}
	in, args := inList(ids)

	// Durations: SQLite has no percentile function, read them at their rank.
	rows, err := s.db.QueryContext(ctx, `SELECT experiment_id, end_ns - start_ns AS d FROM traces
		WHERE experiment_id IN `+in+` ORDER BY experiment_id, d`, args...)
	if err != nil {
		return err
	}
	durations := map[string][]int64{}
	for rows.Next() {
		var name string
		var d int64
		if err := rows.Scan(&name, &d); err != nil {
			rows.Close()
			return err
		}
		durations[name] = append(durations[name], d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for name, ds := range durations {
		n := int64(len(ds))
		byID[name].P50Ns, byID[name].P95Ns = ds[(n-1)/2], ds[p95Rank(n)]
	}

	// The experiments' own scores.
	rows, err = s.db.QueryContext(ctx, `SELECT target, `+scoreCols+` FROM scores
		WHERE scope = 'experiment' AND target IN `+in+` ORDER BY target, name`, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var target string
		sc, err := scanScore(rows, &target)
		if err != nil {
			rows.Close()
			return err
		}
		byID[target].Scores = append(byID[target].Scores, sc)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// Item scores: the trace scores of each item's latest trace.
	directions, err := s.ScoreDirections(ctx)
	if err != nil {
		return err
	}
	latest, largs := latestItems(ids)
	rows, err = s.db.QueryContext(ctx, `WITH latest AS (`+latest+`)
		SELECT l.experiment_id, sc.name, COUNT(*), COUNT(sc.value), MAX(sc.is_bool), AVG(sc.value)
		FROM latest l JOIN scores sc ON sc.scope = 'trace' AND sc.target = l.trace_id
		GROUP BY l.experiment_id, sc.name ORDER BY l.experiment_id, sc.name`, largs...)
	if err != nil {
		return err
	}
	index := map[[2]string]*ItemScoreSummary{}
	for rows.Next() {
		var exp string
		var sum ItemScoreSummary
		var avg sql.NullFloat64
		if err := rows.Scan(&exp, &sum.Name, &sum.Count, &sum.Values, &sum.IsBool, &avg); err != nil {
			rows.Close()
			return err
		}
		if avg.Valid && sum.Values > 0 {
			sum.Avg = &avg.Float64
		}
		sum.Direction = directionOf(directions, sum.Name)
		sum.Labels = []LabelCount{}
		e := byID[exp]
		e.ItemScores = append(e.ItemScores, sum)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, e := range exps {
		for i := range e.ItemScores {
			index[[2]string{e.ID, e.ItemScores[i].Name}] = &e.ItemScores[i]
		}
	}
	rows, err = s.db.QueryContext(ctx, `WITH latest AS (`+latest+`)
		SELECT l.experiment_id, sc.name, sc.label, COUNT(*) AS n
		FROM latest l JOIN scores sc ON sc.scope = 'trace' AND sc.target = l.trace_id
		WHERE sc.label != '' GROUP BY l.experiment_id, sc.name, sc.label
		ORDER BY l.experiment_id, sc.name, n DESC, sc.label`, largs...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var exp, name string
		var lc LabelCount
		if err := rows.Scan(&exp, &name, &lc.Label, &lc.Count); err != nil {
			return err
		}
		sum := index[[2]string{exp, name}]
		if sum == nil {
			continue
		}
		if len(sum.Labels) < MaxLabels {
			sum.Labels = append(sum.Labels, lc)
		} else {
			sum.OtherLabels += lc.Count
		}
	}
	return rows.Err()
}

func directionOf(directions map[string]string, name string) string {
	if d, ok := directions[name]; ok {
		return d
	}
	return DirectionHigher
}

// ExperimentItem is one item of an experiment: its latest trace, its input
// and output (cut; the root span's, else the earliest span's that has them),
// and that trace's scores.
type ExperimentItem struct {
	Item  string       `json:"item"`
	Trace TraceSummary `json:"trace"`
	// Runs counts the item's traces; more than 1 when it was retried.
	Runs   int64   `json:"runs"`
	Input  string  `json:"input"`
	Output string  `json:"output"`
	Scores []Score `json:"scores"`
}

// ExperimentRun is a run listed by its ID and creation time.
type ExperimentRun struct {
	ID        string `json:"id"`
	CreatedNs int64  `json:"created_ns"`
}

// MaxOtherRuns caps the other runs of the same name GetExperiment lists.
const MaxOtherRuns = 20

// ExperimentDetail is one experiment run with a page of its items.
type ExperimentDetail struct {
	Experiment ExperimentSummary `json:"experiment"`
	// OtherRuns are the other runs with the same name, most recent first.
	OtherRuns []ExperimentRun `json:"other_runs"`
	// Matched counts the items that match the search (all of them without
	// one); Items holds the first Limit of them in the order asked.
	Matched int              `json:"matched"`
	Items   []ExperimentItem `json:"items"`
	// Unassigned are the experiment's traces without an item ID, newest
	// first (up to MaxUnassigned); UnassignedCount counts them all.
	Unassigned      []TraceSummary `json:"unassigned"`
	UnassignedCount int64          `json:"unassigned_count"`
}

// ItemOptions selects the items GetExperiment returns.
type ItemOptions struct {
	// Sort is "item" (default, "q2" before "q10"), "duration", "cost",
	// "status" (errors first) or "score:<name>" (by value, else by label;
	// items without the score last).
	Sort string
	// Desc flips the order.
	Desc bool
	// Limit is how many items to return (default 50, at most 500).
	Limit int
	// Query keeps the item IDs that contain it (case ignored).
	Query string
}

// MaxUnassigned caps the traces without an item GetExperiment lists.
const MaxUnassigned = 100

// itemTextMax caps an item's input and output, in characters.
const itemTextMax = 500

// GetExperiment returns an experiment and a page of its items. The summary
// covers every item: ranking loads only each item's latest trace and score
// values, and the texts and full scores are read for the returned page
// only. It returns sql.ErrNoRows if there is no run with this ID.
func (s *Store) GetExperiment(ctx context.Context, id string, o ItemOptions) (*ExperimentDetail, error) {
	if id == "" {
		return nil, sql.ErrNoRows
	}
	if o.Limit <= 0 || o.Limit > 500 {
		o.Limit = 50
	}
	e, err := s.experimentSummary(ctx, id)
	if err != nil {
		return nil, err
	}
	d := &ExperimentDetail{Experiment: *e, OtherRuns: []ExperimentRun{}, Items: []ExperimentItem{}, Unassigned: []TraceSummary{}}

	others, err := s.db.QueryContext(ctx, `SELECT id, created_at FROM experiments WHERE name = ? AND id != ?
		ORDER BY created_at DESC, id DESC LIMIT ?`, e.Name, id, MaxOtherRuns)
	if err != nil {
		return nil, err
	}
	for others.Next() {
		var r ExperimentRun
		if err := others.Scan(&r.ID, &r.CreatedNs); err != nil {
			others.Close()
			return nil, err
		}
		d.OtherRuns = append(d.OtherRuns, r)
	}
	others.Close()
	if err := others.Err(); err != nil {
		return nil, err
	}

	all, err := s.lightItems(ctx, id)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(o.Query))
	var items []*lightItem
	for id, it := range all {
		if q == "" || strings.Contains(strings.ToLower(id), q) {
			items = append(items, it)
		}
	}
	d.Matched = len(items)
	sortItems(items, o)
	for i := 0; i < len(items) && i < o.Limit; i++ {
		d.Items = append(d.Items, items[i].ExperimentItem)
	}
	page := make([]*ExperimentItem, len(d.Items))
	for i := range d.Items {
		page[i] = &d.Items[i]
	}
	if err := s.fillItemTexts(ctx, page, itemTextMax, true); err != nil {
		return nil, err
	}

	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM traces WHERE experiment_id = ? AND item = ''`, id).
		Scan(&d.UnassignedCount); err != nil {
		return nil, err
	}
	if d.UnassignedCount > 0 {
		rows, err := s.db.QueryContext(ctx, `SELECT `+traceCols+` FROM traces WHERE experiment_id = ? AND item = ''
			ORDER BY start_ns DESC, trace_id DESC LIMIT ?`, id, MaxUnassigned)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var t TraceSummary
			if err := scanTrace(rows, &t); err != nil {
				return nil, err
			}
			d.Unassigned = append(d.Unassigned, t)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// sortItems orders an experiment's items as asked; ties by item ID.
func sortItems(items []*lightItem, o ItemOptions) {
	score := strings.TrimPrefix(o.Sort, "score:")
	byScore := strings.HasPrefix(o.Sort, "score:")
	// cmp returns <0, 0 or >0 for a before b in ascending order.
	cmp := func(a, b *lightItem) int {
		num := func(x, y float64) int {
			switch {
			case x < y:
				return -1
			case x > y:
				return 1
			}
			return 0
		}
		switch {
		case o.Sort == "duration":
			return num(float64(a.Trace.EndNs-a.Trace.StartNs), float64(b.Trace.EndNs-b.Trace.StartNs))
		case o.Sort == "cost":
			return num(a.Trace.Cost, b.Trace.Cost)
		case o.Sort == "status":
			// Errors first when ascending.
			return num(statusRank(a.Trace.Status), statusRank(b.Trace.Status))
		case byScore:
			va, okA := a.values[score]
			vb, okB := b.values[score]
			if okA && okB {
				return num(va, vb)
			}
			return strings.Compare(a.labels[score], b.labels[score])
		}
		return 0
	}
	has := func(it *lightItem) bool {
		_, v := it.values[score]
		_, l := it.labels[score]
		return v || l
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if byScore && has(a) != has(b) {
			return has(a) // without the score: last, both ways
		}
		if c := cmp(a, b); c != 0 {
			return (c < 0) != o.Desc
		}
		if o.Sort == "" || o.Sort == "item" {
			return naturalLess(a.Item, b.Item) != o.Desc
		}
		return naturalLess(a.Item, b.Item)
	})
}

func statusRank(s string) float64 {
	if s == "error" {
		return 0
	}
	return 1
}

// experimentSummary returns one run's summary, or sql.ErrNoRows.
func (s *Store) experimentSummary(ctx context.Context, id string) (*ExperimentSummary, error) {
	e, err := scanExperiment(s.db.QueryRowContext(ctx, experimentFrom+` WHERE e.id = ? GROUP BY e.id`, id))
	if err != nil {
		return nil, err
	}
	exps := []ExperimentSummary{e}
	if err := s.fillExperiments(ctx, exps); err != nil {
		return nil, err
	}
	return &exps[0], nil
}

// cutTo cuts s to n characters, marking the cut.
func cutTo(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
