package store

import (
	"context"
	"database/sql"

	"sort"
	"strings"
)

// CompareOptions selects the items a comparison returns. The totals and the
// counts of better and worse items always cover every item.
type CompareOptions struct {
	// Sort ranks the items in both experiments:
	//   - "worse" (default): most scores worse first, then the largest drop;
	//   - "better": the same for improvements;
	//   - "score:<name>": by that score's change, worst first;
	//   - "cost", "duration": by the change, largest increase first;
	//   - "item": by item ID.
	Sort string
	// Reverse flips the order (best first, cheapest first...).
	Reverse bool
	// Limit is how many items in both to return (default 25, at most 500).
	Limit int
	// Query keeps the item IDs that contain it (case ignored).
	Query string
	// OnlyLimit is how many items of each "only in" list to return (default 25).
	OnlyLimit int
}

// ExperimentComparison compares two experiments.
type ExperimentComparison struct {
	A ExperimentSummary `json:"a"`
	B ExperimentSummary `json:"b"`
	// Both counts the items in both experiments; Matched those that match
	// the query (all of them without one). Items holds the first Limit of
	// them in the order asked.
	Both    int        `json:"both"`
	Matched int        `json:"matched"`
	Items   []ItemPair `json:"items"`
	// OnlyACount and OnlyBCount count the items in one experiment only;
	// OnlyA and OnlyB list the first of them, by item ID.
	OnlyACount int              `json:"only_a_count"`
	OnlyBCount int              `json:"only_b_count"`
	OnlyA      []ExperimentItem `json:"only_a"`
	OnlyB      []ExperimentItem `json:"only_b"`
	// Changes count, per score name, the items in both whose value got
	// better, worse or stayed the same from A to B, by the name's direction.
	// For direction "none", Changed counts the values that changed.
	Changes []ScoreChange `json:"changes"`
}

// ItemPair is one item in both experiments.
type ItemPair struct {
	Item string         `json:"item"`
	A    ExperimentItem `json:"a"`
	B    ExperimentItem `json:"b"`
	// Worse and Better count the item's scores that got worse or better.
	Worse  int `json:"worse"`
	Better int `json:"better"`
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

// compareTextMax caps the input shown per compared item.
const compareTextMax = 200

// lightItem is an item's latest trace with its trace scores' values only:
// enough to rank every item without loading texts.
type lightItem struct {
	ExperimentItem
	values map[string]float64 // score name -> value (booleans 1 and 0)
	labels map[string]string  // score name -> label, for scores with one
}

func (s *Store) lightItems(ctx context.Context, id string) (map[string]*lightItem, error) {
	latest, largs := latestItems([]string{id})
	var cols []string
	for _, c := range strings.Split(traceCols, ",") {
		cols = append(cols, "t."+strings.TrimSpace(c))
	}
	rows, err := s.db.QueryContext(ctx, `WITH latest AS (`+latest+`)
		SELECT l.runs, `+strings.Join(cols, ", ")+` FROM latest l JOIN traces t ON t.trace_id = l.trace_id`, largs...)
	if err != nil {
		return nil, err
	}
	items := map[string]*lightItem{}
	byTrace := map[string]*lightItem{}
	for rows.Next() {
		it := &lightItem{values: map[string]float64{}, labels: map[string]string{}}
		if err := scanTrace(rows, &it.Trace, &it.Runs); err != nil {
			rows.Close()
			return nil, err
		}
		it.Item, it.Scores = it.Trace.Item, []Score{}
		items[it.Item] = it
		byTrace[it.Trace.TraceID] = it
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = s.db.QueryContext(ctx, `WITH latest AS (`+latest+`)
		SELECT sc.target, sc.name, sc.value, COALESCE(sc.label, '') FROM latest l
		JOIN scores sc ON sc.scope = 'trace' AND sc.target = l.trace_id`, largs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var target, n, label string
		var v sql.NullFloat64
		if err := rows.Scan(&target, &n, &v, &label); err != nil {
			return nil, err
		}
		if it := byTrace[target]; it != nil {
			if v.Valid {
				it.values[n] = v.Float64
			}
			if label != "" {
				it.labels[n] = label
			}
		}
	}
	return items, rows.Err()
}

// CompareExperiments compares the runs a and b. It returns sql.ErrNoRows if
// either is not a run.
func (s *Store) CompareExperiments(ctx context.Context, a, b string, o CompareOptions) (*ExperimentComparison, error) {
	if o.Limit <= 0 || o.Limit > 500 {
		o.Limit = 25
	}
	if o.OnlyLimit <= 0 || o.OnlyLimit > 500 {
		o.OnlyLimit = 25
	}
	sa, err := s.experimentSummary(ctx, a)
	if err != nil {
		return nil, err
	}
	sb, err := s.experimentSummary(ctx, b)
	if err != nil {
		return nil, err
	}
	ia, err := s.lightItems(ctx, a)
	if err != nil {
		return nil, err
	}
	ib, err := s.lightItems(ctx, b)
	if err != nil {
		return nil, err
	}
	directions, err := s.ScoreDirections(ctx)
	if err != nil {
		return nil, err
	}
	c := &ExperimentComparison{A: *sa, B: *sb, Items: []ItemPair{}, OnlyA: []ExperimentItem{}, OnlyB: []ExperimentItem{}, Changes: []ScoreChange{}}

	// Each score's range over both experiments, so changes of scores on
	// different scales weigh the same (a flipped boolean is a full change).
	lo, hi := map[string]float64{}, map[string]float64{}
	for _, m := range []map[string]*lightItem{ia, ib} {
		for _, it := range m {
			for n, v := range it.values {
				if l, ok := lo[n]; !ok || v < l {
					lo[n] = v
				}
				if h, ok := hi[n]; !ok || v > h {
					hi[n] = v
				}
			}
		}
	}
	type ranked struct {
		pair *ItemPair
		la   *lightItem
		lb   *lightItem
		drop float64 // sum of scaled drops
		gain float64 // sum of scaled gains
	}
	var pairs []ranked
	var onlyA, onlyB []*lightItem
	changes := map[string]*ScoreChange{}
	q := strings.ToLower(strings.TrimSpace(o.Query))
	for id, x := range ia {
		y, ok := ib[id]
		if !ok {
			onlyA = append(onlyA, x)
			continue
		}
		c.Both++
		r := ranked{pair: &ItemPair{Item: id}, la: x, lb: y}
		for n, va := range x.values {
			vb, ok := y.values[n]
			if !ok {
				continue
			}
			dir := directionOf(directions, n)
			ch := changes[n]
			if ch == nil {
				ch = &ScoreChange{Name: n, Direction: dir}
				changes[n] = ch
			}
			scale := hi[n] - lo[n]
			switch {
			case va == vb:
				ch.Same++
			case dir == DirectionNone:
				ch.Changed++
			default:
				d := (vb - va) / scale
				if dir == DirectionLower {
					d = -d
				}
				if d > 0 {
					ch.Better++
					r.pair.Better++
					r.gain += d
				} else {
					ch.Worse++
					r.pair.Worse++
					r.drop -= d
				}
			}
		}
		if q == "" || strings.Contains(strings.ToLower(id), q) {
			pairs = append(pairs, r)
		}
	}
	for id, y := range ib {
		if _, ok := ia[id]; !ok {
			onlyB = append(onlyB, y)
		}
	}
	c.Matched = len(pairs)
	for _, ch := range changes {
		c.Changes = append(c.Changes, *ch)
	}
	sort.Slice(c.Changes, func(i, j int) bool { return c.Changes[i].Name < c.Changes[j].Name })

	// The key to sort by, larger first; ties by item ID.
	byItem := false
	key := func(r ranked) (float64, float64, bool) {
		dur := func(t TraceSummary) float64 { return float64(t.EndNs - t.StartNs) }
		switch {
		case o.Sort == "better":
			return float64(r.pair.Better), r.gain, true
		case o.Sort == "cost":
			return r.lb.Trace.Cost - r.la.Trace.Cost, 0, true
		case o.Sort == "duration":
			return dur(r.lb.Trace) - dur(r.la.Trace), 0, true
		case strings.HasPrefix(o.Sort, "score:"):
			n := strings.TrimPrefix(o.Sort, "score:")
			va, okA := r.la.values[n]
			vb, okB := r.lb.values[n]
			if !okA || !okB {
				return 0, 0, false // without the score: last
			}
			d := va - vb // a drop first
			if directionOf(directions, n) == DirectionLower {
				d = -d
			}
			return d, 0, true
		case o.Sort == "item":
			byItem = true
			return 0, 0, true
		default: // worse
			return float64(r.pair.Worse), r.drop, true
		}
	}
	type keyed struct {
		r      ranked
		k1, k2 float64
		ok     bool
	}
	ks := make([]keyed, len(pairs))
	for i, r := range pairs {
		k1, k2, ok := key(r)
		ks[i] = keyed{r, k1, k2, ok}
	}
	sort.Slice(ks, func(i, j int) bool {
		x, y := ks[i], ks[j]
		if x.ok != y.ok {
			return x.ok
		}
		if !byItem && x.ok {
			if x.k1 != y.k1 {
				return (x.k1 > y.k1) != o.Reverse
			}
			if x.k2 != y.k2 {
				return (x.k2 > y.k2) != o.Reverse
			}
		}
		if byItem {
			return naturalLess(x.r.pair.Item, y.r.pair.Item) != o.Reverse
		}
		return naturalLess(x.r.pair.Item, y.r.pair.Item)
	})

	var page []*ExperimentItem
	for i := 0; i < len(ks) && i < o.Limit; i++ {
		r := ks[i].r
		r.pair.A, r.pair.B = r.la.ExperimentItem, r.lb.ExperimentItem
		c.Items = append(c.Items, *r.pair)
	}
	for i := range c.Items {
		page = append(page, &c.Items[i].A, &c.Items[i].B)
	}
	c.OnlyACount, c.OnlyBCount = len(onlyA), len(onlyB)
	for _, only := range []struct {
		from []*lightItem
		to   *[]ExperimentItem
	}{{onlyA, &c.OnlyA}, {onlyB, &c.OnlyB}} {
		sort.Slice(only.from, func(i, j int) bool { return naturalLess(only.from[i].Item, only.from[j].Item) })
		for i := 0; i < len(only.from) && i < o.OnlyLimit; i++ {
			*only.to = append(*only.to, only.from[i].ExperimentItem)
		}
	}
	for _, list := range [][]ExperimentItem{c.OnlyA, c.OnlyB} {
		for i := range list {
			page = append(page, &list[i])
		}
	}
	if err := s.fillItemTexts(ctx, page, compareTextMax, false); err != nil {
		return nil, err
	}
	return c, nil
}

// fillItemTexts sets the input (cut to max characters), the output too if
// withOutput, and the full scores of the given items, by their trace: the
// root span's texts, else those of the earliest non-LLM span that has them.
func (s *Store) fillItemTexts(ctx context.Context, items []*ExperimentItem, max int, withOutput bool) error {
	if len(items) == 0 {
		return nil
	}
	byTrace := map[string][]*ExperimentItem{}
	var ids []string
	for _, it := range items {
		if _, ok := byTrace[it.Trace.TraceID]; !ok {
			ids = append(ids, it.Trace.TraceID)
		}
		byTrace[it.Trace.TraceID] = append(byTrace[it.Trace.TraceID], it)
	}
	in, args := inList(ids)
	outMax := 0
	if withOutput {
		outMax = max + 1
	}
	rows, err := s.db.QueryContext(ctx, `SELECT s.trace_id, s.parent_id = '' AS root,
			COALESCE(substr(json_extract(p.data, '$.input'), 1, ?), ''),
			COALESCE(substr(json_extract(p.data, '$.output'), 1, ?), '')
		FROM spans s JOIN payloads p ON p.trace_id = s.trace_id AND p.span_id = s.span_id
		WHERE s.trace_id IN `+in+` AND s.kind != 'llm'
			AND (json_extract(p.data, '$.input') != '' OR (? AND json_extract(p.data, '$.output') != ''))
		ORDER BY s.trace_id, root DESC, s.start_ns`, append(append([]any{max + 1, outMax}, args...), withOutput)...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, input, output string
		var root bool
		if err := rows.Scan(&id, &root, &input, &output); err != nil {
			rows.Close()
			return err
		}
		for _, it := range byTrace[id] {
			if it.Input == "" {
				it.Input = cutTo(input, max)
			}
			if withOutput && it.Output == "" {
				it.Output = cutTo(output, max)
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT target, `+scoreCols+` FROM scores
		WHERE scope = 'trace' AND target IN `+in+` ORDER BY target, name`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var target string
		sc, err := scanScore(rows, &target)
		if err != nil {
			return err
		}
		for _, it := range byTrace[target] {
			it.Scores = append(it.Scores, sc)
		}
	}
	return rows.Err()
}

// naturalLess orders "q2" before "q10": runs of digits compare as numbers.
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := digits(a), digits(b)
		if da > 0 && db > 0 {
			na, nb := strings.TrimLeft(a[:da], "0"), strings.TrimLeft(b[:db], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digits(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}
