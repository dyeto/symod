package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ExperimentSummary is one experiment: the traces that share a
// symod.experiment.name, added up. Cost, tokens and errors count every trace,
// retries included; scores count the latest trace of each item.
type ExperimentSummary struct {
	Name string `json:"name"`
	// Service is the project of its traces (the first by name if they differ).
	Service string `json:"service"`
	// FirstNs and LastNs are when the first and the latest trace started;
	// EndNs when the last one ended. The list is ordered by LastNs.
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
	// Scores are the experiment's own scores (sent with "experiment" as target).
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

const experimentCols = `experiment, MIN(service), MIN(start_ns), MAX(start_ns), MAX(end_ns), COUNT(*),
	COUNT(DISTINCT NULLIF(item, '')), SUM(status = 'error'), SUM(tokens_in), SUM(tokens_out), SUM(cost), SUM(unpriced)`

func scanExperiment(sc interface{ Scan(...any) error }) (ExperimentSummary, error) {
	var e ExperimentSummary
	err := sc.Scan(&e.Name, &e.Service, &e.FirstNs, &e.LastNs, &e.EndNs, &e.Traces, &e.Items, &e.Errors,
		&e.TokensIn, &e.TokensOut, &e.Cost, &e.Unpriced)
	e.Scores, e.ItemScores = []Score{}, []ItemScoreSummary{}
	return e, err
}

// ExperimentFilter selects experiments for the list.
type ExperimentFilter struct {
	Service string
	Limit   int
	// Cursor continues after the last row of the previous page: "<last_ns>:<name>".
	Cursor string
}

// ListExperiments returns experiments, most recently run first, and the
// cursor for the next page ("" if none). With a service, only that
// project's traces are counted.
func (s *Store) ListExperiments(ctx context.Context, f ExperimentFilter) ([]ExperimentSummary, string, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	q := `SELECT ` + experimentCols + ` FROM traces WHERE experiment != ''`
	var args []any
	if f.Service != "" {
		q += " AND service = ?"
		args = append(args, f.Service)
	}
	q += " GROUP BY experiment"
	if f.Cursor != "" {
		v, name, ok := strings.Cut(f.Cursor, ":")
		ns, err := strconv.ParseInt(v, 10, 64) // bound as an integer, as in ListSessions
		if !ok || err != nil {
			return nil, "", ErrBadCursor
		}
		q += " HAVING MAX(start_ns) < ? OR (MAX(start_ns) = ? AND experiment < ?)"
		args = append(args, ns, ns, name)
	}
	q += " ORDER BY MAX(start_ns) DESC, experiment DESC LIMIT ?"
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
		next = fmt.Sprintf("%d:%s", last.LastNs, last.Name)
	}
	if err := s.fillExperiments(ctx, out, f.Service); err != nil {
		return nil, "", err
	}
	return out, next, nil
}

// inList returns "(?,?,…)" and the names as arguments.
func inList(names []string) (string, []any) {
	args := make([]any, len(names))
	for i, n := range names {
		args[i] = n
	}
	return "(" + strings.TrimSuffix(strings.Repeat("?,", len(names)), ",") + ")", args
}

// latestItems selects, for the given experiments, the latest trace of each
// item: (experiment, item, trace_id, runs). Its arguments are the names, then
// the service if not "".
func latestItems(names []string, service string) (string, []any) {
	in, args := inList(names)
	q := `SELECT experiment, item, trace_id, runs FROM (
		SELECT experiment, item, trace_id,
			ROW_NUMBER() OVER (PARTITION BY experiment, item ORDER BY start_ns DESC, trace_id DESC) AS rn,
			COUNT(*) OVER (PARTITION BY experiment, item) AS runs
		FROM traces WHERE item != '' AND experiment IN ` + in
	if service != "" {
		q += " AND service = ?"
		args = append(args, service)
	}
	return q + `) WHERE rn = 1`, args
}

// fillExperiments adds durations, the experiment scores and the item score
// summaries to experiments.
func (s *Store) fillExperiments(ctx context.Context, exps []ExperimentSummary, service string) error {
	if len(exps) == 0 {
		return nil
	}
	names := make([]string, len(exps))
	byName := map[string]*ExperimentSummary{}
	for i := range exps {
		names[i] = exps[i].Name
		byName[exps[i].Name] = &exps[i]
	}
	in, args := inList(names)

	// Durations: SQLite has no percentile function, read them at their rank.
	q := `SELECT experiment, end_ns - start_ns AS d FROM traces WHERE experiment IN ` + in
	dargs := append([]any{}, args...)
	if service != "" {
		q += " AND service = ?"
		dargs = append(dargs, service)
	}
	rows, err := s.db.QueryContext(ctx, q+" ORDER BY experiment, d", dargs...)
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
		byName[name].P50Ns, byName[name].P95Ns = ds[(n-1)/2], ds[p95Rank(n)]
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
		byName[target].Scores = append(byName[target].Scores, sc)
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
	latest, largs := latestItems(names, service)
	rows, err = s.db.QueryContext(ctx, `WITH latest AS (`+latest+`)
		SELECT l.experiment, sc.name, COUNT(*), COUNT(sc.value), MAX(sc.is_bool), AVG(sc.value)
		FROM latest l JOIN scores sc ON sc.scope = 'trace' AND sc.target = l.trace_id
		GROUP BY l.experiment, sc.name ORDER BY l.experiment, sc.name`, largs...)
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
		e := byName[exp]
		e.ItemScores = append(e.ItemScores, sum)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, e := range exps {
		for i := range e.ItemScores {
			index[[2]string{e.Name, e.ItemScores[i].Name}] = &e.ItemScores[i]
		}
	}
	rows, err = s.db.QueryContext(ctx, `WITH latest AS (`+latest+`)
		SELECT l.experiment, sc.name, sc.label, COUNT(*) AS n
		FROM latest l JOIN scores sc ON sc.scope = 'trace' AND sc.target = l.trace_id
		WHERE sc.label != '' GROUP BY l.experiment, sc.name, sc.label
		ORDER BY l.experiment, sc.name, n DESC, sc.label`, largs...)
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

// ExperimentDetail is one experiment with a page of its items.
type ExperimentDetail struct {
	Experiment ExperimentSummary `json:"experiment"`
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
// only. It returns sql.ErrNoRows if no trace has this experiment name.
func (s *Store) GetExperiment(ctx context.Context, name string, o ItemOptions) (*ExperimentDetail, error) {
	if name == "" {
		return nil, sql.ErrNoRows
	}
	if o.Limit <= 0 || o.Limit > 500 {
		o.Limit = 50
	}
	e, err := s.experimentSummary(ctx, name)
	if err != nil {
		return nil, err
	}
	d := &ExperimentDetail{Experiment: *e, Items: []ExperimentItem{}, Unassigned: []TraceSummary{}}

	all, err := s.lightItems(ctx, name)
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

	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM traces WHERE experiment = ? AND item = ''`, name).
		Scan(&d.UnassignedCount); err != nil {
		return nil, err
	}
	if d.UnassignedCount > 0 {
		rows, err := s.db.QueryContext(ctx, `SELECT `+traceCols+` FROM traces WHERE experiment = ? AND item = ''
			ORDER BY start_ns DESC, trace_id DESC LIMIT ?`, name, MaxUnassigned)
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

// experimentSummary returns one experiment's summary, or sql.ErrNoRows.
func (s *Store) experimentSummary(ctx context.Context, name string) (*ExperimentSummary, error) {
	e, err := scanExperiment(s.db.QueryRowContext(ctx,
		`SELECT `+experimentCols+` FROM traces WHERE experiment = ? GROUP BY experiment`, name))
	if err != nil {
		return nil, err
	}
	exps := []ExperimentSummary{e}
	if err := s.fillExperiments(ctx, exps, ""); err != nil {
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
