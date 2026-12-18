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

// ExperimentDetail is one experiment with its items.
type ExperimentDetail struct {
	Experiment ExperimentSummary `json:"experiment"`
	Items      []ExperimentItem  `json:"items"`
	// Unassigned are the experiment's traces without an item ID, newest
	// first (up to MaxUnassigned); UnassignedCount counts them all.
	Unassigned      []TraceSummary `json:"unassigned"`
	UnassignedCount int64          `json:"unassigned_count"`
}

// MaxItems caps the items GetExperiment returns; the summary counts them all.
const MaxItems = 10000

// MaxUnassigned caps the traces without an item GetExperiment lists.
const MaxUnassigned = 100

// itemTextMax caps an item's input and output, in characters.
const itemTextMax = 500

// GetExperiment returns an experiment and its items, by item ID. It returns
// sql.ErrNoRows if no trace has this experiment name.
func (s *Store) GetExperiment(ctx context.Context, name string) (*ExperimentDetail, error) {
	if name == "" {
		return nil, sql.ErrNoRows
	}
	e, err := scanExperiment(s.db.QueryRowContext(ctx,
		`SELECT `+experimentCols+` FROM traces WHERE experiment = ? GROUP BY experiment`, name))
	if err != nil {
		return nil, err
	}
	exps := []ExperimentSummary{e}
	if err := s.fillExperiments(ctx, exps, ""); err != nil {
		return nil, err
	}
	d := &ExperimentDetail{Experiment: exps[0], Items: []ExperimentItem{}, Unassigned: []TraceSummary{}}

	latest, largs := latestItems([]string{name}, "")
	var cols []string
	for _, c := range strings.Split(traceCols, ",") {
		cols = append(cols, "t."+strings.TrimSpace(c))
	}
	rows, err := s.db.QueryContext(ctx, `WITH latest AS (`+latest+`)
		SELECT l.runs, `+strings.Join(cols, ", ")+` FROM latest l JOIN traces t ON t.trace_id = l.trace_id
		ORDER BY t.item LIMIT ?`, append(largs, MaxItems)...)
	if err != nil {
		return nil, err
	}
	byTrace := map[string]*ExperimentItem{}
	for rows.Next() {
		var it ExperimentItem
		if err := scanTrace(rows, &it.Trace, &it.Runs); err != nil {
			rows.Close()
			return nil, err
		}
		it.Item, it.Scores = it.Trace.Item, []Score{}
		d.Items = append(d.Items, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range d.Items {
		byTrace[d.Items[i].Trace.TraceID] = &d.Items[i]
	}

	// Input and output: the root span's, else those of the earliest span
	// that has them (an instrumented framework under a plain item span).
	rows, err = s.db.QueryContext(ctx, `WITH latest AS (`+latest+`)
		SELECT s.trace_id, s.parent_id = '' AS root,
			COALESCE(substr(json_extract(p.data, '$.input'), 1, ?), ''),
			COALESCE(substr(json_extract(p.data, '$.output'), 1, ?), '')
		FROM latest l JOIN spans s ON s.trace_id = l.trace_id
		JOIN payloads p ON p.trace_id = s.trace_id AND p.span_id = s.span_id
		WHERE s.kind != 'llm' AND (json_extract(p.data, '$.input') != '' OR json_extract(p.data, '$.output') != '')
		ORDER BY s.trace_id, root DESC, s.start_ns`, append(append([]any{}, largs...), itemTextMax+1, itemTextMax+1)...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, in, out string
		var root bool
		if err := rows.Scan(&id, &root, &in, &out); err != nil {
			rows.Close()
			return nil, err
		}
		if it := byTrace[id]; it != nil {
			if it.Input == "" {
				it.Input = cutText(in)
			}
			if it.Output == "" {
				it.Output = cutText(out)
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = s.db.QueryContext(ctx, `WITH latest AS (`+latest+`)
		SELECT sc.target, `+scoreCols+` FROM latest l JOIN scores sc ON sc.scope = 'trace' AND sc.target = l.trace_id
		ORDER BY sc.target, sc.name`, largs...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var target string
		sc, err := scanScore(rows, &target)
		if err != nil {
			rows.Close()
			return nil, err
		}
		if it := byTrace[target]; it != nil {
			it.Scores = append(it.Scores, sc)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM traces WHERE experiment = ? AND item = ''`, name).
		Scan(&d.UnassignedCount); err != nil {
		return nil, err
	}
	if d.UnassignedCount > 0 {
		rows, err = s.db.QueryContext(ctx, `SELECT `+traceCols+` FROM traces WHERE experiment = ? AND item = ''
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

// cutText cuts s to itemTextMax characters, marking the cut.
func cutText(s string) string {
	r := []rune(s)
	if len(r) <= itemTextMax {
		return s
	}
	return string(r[:itemTextMax]) + "…"
}

// ExperimentComparison compares two experiments item by item.
type ExperimentComparison struct {
	A ExperimentSummary `json:"a"`
	B ExperimentSummary `json:"b"`
	// Items are the items in both, by item ID.
	Items []ItemPair `json:"items"`
	// OnlyA and OnlyB are the items in one experiment only.
	OnlyA []ExperimentItem `json:"only_a"`
	OnlyB []ExperimentItem `json:"only_b"`
	// Changes count, per item score name, the items whose value got better,
	// worse or stayed the same from A to B, by the name's direction. For
	// direction "none", Changed counts the items whose value changed.
	Changes []ScoreChange `json:"changes"`
}

// ItemPair is one item in both experiments.
type ItemPair struct {
	Item string         `json:"item"`
	A    ExperimentItem `json:"a"`
	B    ExperimentItem `json:"b"`
}

// ScoreChange counts the changes of one score name between two experiments.
type ScoreChange struct {
	Name      string `json:"name"`
	Direction string `json:"direction"`
	Better    int    `json:"better"`
	Worse     int    `json:"worse"`
	Same      int    `json:"same"`
	Changed   int    `json:"changed"`
}

// CompareExperiments compares a and b. It returns sql.ErrNoRows if either
// does not exist.
func (s *Store) CompareExperiments(ctx context.Context, a, b string) (*ExperimentComparison, error) {
	da, err := s.GetExperiment(ctx, a)
	if err != nil {
		return nil, err
	}
	db, err := s.GetExperiment(ctx, b)
	if err != nil {
		return nil, err
	}
	directions, err := s.ScoreDirections(ctx)
	if err != nil {
		return nil, err
	}
	c := &ExperimentComparison{A: da.Experiment, B: db.Experiment, Items: []ItemPair{},
		OnlyA: []ExperimentItem{}, OnlyB: []ExperimentItem{}, Changes: []ScoreChange{}}
	inB := map[string]ExperimentItem{}
	for _, it := range db.Items {
		inB[it.Item] = it
	}
	changes := map[string]*ScoreChange{}
	for _, ia := range da.Items {
		ib, ok := inB[ia.Item]
		if !ok {
			c.OnlyA = append(c.OnlyA, ia)
			continue
		}
		delete(inB, ia.Item)
		c.Items = append(c.Items, ItemPair{Item: ia.Item, A: ia, B: ib})
		for _, sa := range ia.Scores {
			va, ok := numeric(sa.Value)
			if !ok {
				continue
			}
			for _, sb := range ib.Scores {
				vb, ok := numeric(sb.Value)
				if sb.Name != sa.Name || !ok {
					continue
				}
				ch := changes[sa.Name]
				if ch == nil {
					ch = &ScoreChange{Name: sa.Name, Direction: directionOf(directions, sa.Name)}
					changes[sa.Name] = ch
				}
				switch {
				case va == vb:
					ch.Same++
				case ch.Direction == DirectionNone:
					ch.Changed++
				case (vb > va) == (ch.Direction == DirectionHigher):
					ch.Better++
				default:
					ch.Worse++
				}
			}
		}
	}
	for _, it := range db.Items {
		if _, ok := inB[it.Item]; ok {
			c.OnlyB = append(c.OnlyB, it)
		}
	}
	for _, ch := range changes {
		c.Changes = append(c.Changes, *ch)
	}
	sort.Slice(c.Changes, func(i, j int) bool { return c.Changes[i].Name < c.Changes[j].Name })
	return c, nil
}

// numeric reads a score value as a number: booleans are 1 and 0.
func numeric(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}
