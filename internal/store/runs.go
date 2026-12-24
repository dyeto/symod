package store

import "context"

// ExperimentPut creates or updates a run (PUT /v1/experiments/{id}).
type ExperimentPut struct {
	ID   string
	Name string
	// Service is set when not "": on a new run, or on one without a project.
	Service string
	// Metadata is a JSON object; nil leaves it unchanged.
	Metadata []byte
	// Ended marks the run ended at NowNs.
	Ended bool
	NowNs int64
}

// PutExperiment creates the run, or updates an existing one: it keeps its
// name, gets the project if it had none, the metadata if sent, and the end
// time if ended.
func (s *Store) PutExperiment(ctx context.Context, p ExperimentPut) error {
	var meta, ended any
	if p.Metadata != nil {
		meta = string(p.Metadata)
	}
	if p.Ended {
		ended = p.NowNs
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err := s.db.ExecContext(ctx, `INSERT INTO experiments (id, name, service, metadata, created_at, ended_at)
		VALUES (?1, ?2, ?3, COALESCE(?4, ''), ?5, ?6)
		ON CONFLICT (id) DO UPDATE SET
			service = CASE WHEN experiments.service = '' THEN excluded.service ELSE experiments.service END,
			metadata = COALESCE(?4, experiments.metadata),
			ended_at = COALESCE(?6, experiments.ended_at)`,
		p.ID, p.Name, p.Service, meta, p.NowNs, ended)
	return err
}

// ExperimentName is an experiment name with its number of runs.
type ExperimentName struct {
	Name string `json:"name"`
	Runs int    `json:"runs"`
	// LastNs is when its latest run was created; the list is ordered by it.
	LastNs int64 `json:"last_ns"`
}

// ExperimentNames returns the experiment names, most recently run first,
// with a service only that project's runs.
func (s *Store) ExperimentNames(ctx context.Context, service string) ([]ExperimentName, error) {
	q := `SELECT name, COUNT(*), MAX(created_at) FROM experiments`
	var args []any
	if service != "" {
		q += " WHERE service = ?"
		args = append(args, service)
	}
	rows, err := s.db.QueryContext(ctx, q+" GROUP BY name ORDER BY MAX(created_at) DESC, name", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExperimentName{}
	for rows.Next() {
		var n ExperimentName
		if err := rows.Scan(&n.Name, &n.Runs, &n.LastNs); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// deleteBatch is how many traces one delete transaction removes, so ingest
// is not held up for long.
const deleteBatch = 500

// DeleteExperiment deletes a run: its traces with their spans, payloads and
// trace and span scores, batch by batch, then its experiment scores and the
// run itself, last, so an interrupted delete leaves the run listed and can
// be run again. It returns the number of traces deleted, or sql.ErrNoRows if
// there is no such run.
func (s *Store) DeleteExperiment(ctx context.Context, id string) (int, error) {
	var one int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM experiments WHERE id = ?`, id).Scan(&one); err != nil {
		return 0, err
	}
	total := 0
	for {
		n, _, err := s.deleteTraces(ctx, `SELECT trace_id, session_id FROM traces WHERE experiment_id = ? LIMIT ?`, id)
		if err != nil {
			return total, err
		}
		total += n
		if n < deleteBatch {
			break
		}
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return total, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM scores WHERE scope = 'experiment' AND target = ?`, id); err != nil {
		return total, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM experiments WHERE id = ?`, id); err != nil {
		return total, err
	}
	return total, tx.Commit()
}

// deleteTraces deletes, in one transaction, up to deleteBatch traces chosen
// by sel (which selects trace_id, session_id and takes arg, then the limit),
// with their spans, payloads and trace and span scores. It returns how many
// it deleted and their sessions.
func (s *Store) deleteTraces(ctx context.Context, sel string, arg any) (int, []string, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, sel, arg, deleteBatch)
	if err != nil {
		return 0, nil, err
	}
	var ids []string
	var sessions []string
	seen := map[string]bool{}
	for rows.Next() {
		var id, session string
		if err := rows.Scan(&id, &session); err != nil {
			rows.Close()
			return 0, nil, err
		}
		ids = append(ids, id)
		if session != "" && !seen[session] {
			seen[session] = true
			sessions = append(sessions, session)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, nil, err
	}
	if len(ids) == 0 {
		return 0, nil, nil
	}
	in, args := inList(ids)
	for _, q := range []string{
		`DELETE FROM spans WHERE trace_id IN ` + in,
		`DELETE FROM payloads WHERE trace_id IN ` + in,
		`DELETE FROM scores WHERE scope IN ('trace', 'span') AND target IN ` + in,
		`DELETE FROM traces WHERE trace_id IN ` + in,
	} {
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return 0, nil, err
		}
	}
	return len(ids), sessions, tx.Commit()
}

// PruneResult counts what DeleteOldTraces deleted.
type PruneResult struct {
	Traces        int
	SessionScores int
}

// DeleteOldTraces deletes the traces started before cutoffNs that are not
// in an experiment run, batch by batch, with their spans, payloads and trace
// and span scores. It then deletes the scores of the sessions those traces
// belonged to when no trace of the session is left: a session score sent
// before its traces is kept.
func (s *Store) DeleteOldTraces(ctx context.Context, cutoffNs int64) (PruneResult, error) {
	var res PruneResult
	for {
		n, sessions, err := s.deleteTraces(ctx, `SELECT trace_id, session_id FROM traces
			WHERE experiment_id = '' AND start_ns < ? ORDER BY start_ns LIMIT ?`, cutoffNs)
		if err != nil {
			return res, err
		}
		res.Traces += n
		if len(sessions) > 0 {
			m, err := s.deleteOrphanSessionScores(ctx, sessions)
			if err != nil {
				return res, err
			}
			res.SessionScores += m
		}
		if n < deleteBatch || ctx.Err() != nil {
			return res, ctx.Err()
		}
	}
}

func (s *Store) deleteOrphanSessionScores(ctx context.Context, sessions []string) (int, error) {
	in, args := inList(sessions)
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	r, err := s.db.ExecContext(ctx, `DELETE FROM scores WHERE scope = 'session' AND target IN `+in+`
		AND NOT EXISTS (SELECT 1 FROM traces WHERE session_id != '' AND session_id = scores.target)`, args...)
	if err != nil {
		return 0, err
	}
	n, err := r.RowsAffected()
	return int(n), err
}
