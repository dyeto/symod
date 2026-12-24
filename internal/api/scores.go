package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dyeto/symod/internal/store"
)

// Limits of POST /v1/scores.
const (
	maxScoreBody   = 1 << 20
	maxScoreBatch  = 1000
	maxLabel       = 100
	maxExplanation = 2000
	maxTargetName  = 200
)

// scoreIn is one score as sent by the user's code. Value is kept raw to tell
// a boolean from a number.
type scoreIn struct {
	TraceID      string          `json:"trace_id"`
	SpanID       string          `json:"span_id"`
	ExperimentID string          `json:"experiment_id"`
	SessionID    string          `json:"session_id"`
	Name         string          `json:"name"`
	Value        json.RawMessage `json:"value"`
	Label        *string         `json:"label"`
	Explanation  string          `json:"explanation"`
	Source       string          `json:"source"`
}

// badRequest is a validation error, with the position of the score in a batch (-1 for a single score).
type badRequest struct {
	index int
	msg   string
}

func (e *badRequest) Error() string { return e.msg }

func writeBad(w http.ResponseWriter, err *badRequest) {
	body := map[string]any{"error": err.msg}
	if err.index >= 0 {
		body["index"] = err.index
	}
	writeJSON(w, http.StatusBadRequest, body)
}

// readScoreBody reads a JSON body holding one score object or
// {"scores": [...]}, and returns the objects and whether it was a batch.
func readScoreBody(w http.ResponseWriter, r *http.Request) ([]json.RawMessage, bool, int, error) {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "application/json" {
		return nil, false, http.StatusUnsupportedMediaType, errors.New("send JSON with Content-Type: application/json")
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxScoreBody))
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return nil, false, http.StatusRequestEntityTooLarge, errors.New("request larger than 1 MB")
	}
	if err != nil {
		return nil, false, http.StatusBadRequest, errors.New("cannot read body")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(body, &obj); err != nil || obj == nil {
		return nil, false, http.StatusBadRequest, errors.New("body must be a JSON object")
	}
	if raw, ok := obj["scores"]; ok && len(obj) == 1 {
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, true, http.StatusBadRequest, errors.New(`"scores" must be an array of objects`)
		}
		if len(items) == 0 || len(items) > maxScoreBatch {
			return nil, true, http.StatusBadRequest, fmt.Errorf(`"scores" must hold 1 to %d scores`, maxScoreBatch)
		}
		return items, true, 0, nil
	}
	return []json.RawMessage{body}, false, 0, nil
}

// decodeStrict decodes one score object, refusing unknown fields to catch
// typos such as "comment" for "explanation".
func decodeStrict(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		if f, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
			return fmt.Errorf("unknown field %s", f)
		}
		return errors.New("each score must be a JSON object with the documented fields")
	}
	return nil
}

func isHex(s string, n int) bool {
	if len(s) != n || strings.Trim(s, "0") == "" {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// target validates the target fields: exactly one of trace_id (with an
// optional span_id), experiment_id or session_id.
func (in *scoreIn) target() (scope, target, spanID string, err error) {
	set := 0
	for _, v := range []string{in.TraceID, in.ExperimentID, in.SessionID} {
		if v != "" {
			set++
		}
	}
	if set != 1 {
		return "", "", "", errors.New("give exactly one target: trace_id (with an optional span_id), experiment_id or session_id")
	}
	switch {
	case in.TraceID != "":
		id := strings.ToLower(in.TraceID)
		if !isHex(id, 32) {
			return "", "", "", errors.New("trace_id must be 32 hex characters, not all zero")
		}
		if in.SpanID == "" {
			return store.ScopeTrace, id, "", nil
		}
		span := strings.ToLower(in.SpanID)
		if !isHex(span, 16) {
			return "", "", "", errors.New("span_id must be 16 hex characters, not all zero")
		}
		return store.ScopeSpan, id, span, nil
	case in.SpanID != "":
		return "", "", "", errors.New("span_id needs trace_id")
	case in.ExperimentID != "":
		if utf8.RuneCountInString(in.ExperimentID) > maxTargetName {
			return "", "", "", fmt.Errorf("experiment_id must be at most %d characters", maxTargetName)
		}
		return store.ScopeExperiment, in.ExperimentID, "", nil
	default:
		if utf8.RuneCountInString(in.SessionID) > maxTargetName {
			return "", "", "", fmt.Errorf("session_id must be at most %d characters", maxTargetName)
		}
		return store.ScopeSession, in.SessionID, "", nil
	}
}

// validate turns a received score into one to store.
func (in *scoreIn) validate() (store.ScoreWrite, error) {
	var out store.ScoreWrite
	var err error
	if out.Scope, out.Target, out.SpanID, err = in.target(); err != nil {
		return out, err
	}
	if !store.ValidScoreName(in.Name) {
		return out, errors.New("name must be 1 to 64 letters, digits, '_', '-' or '.'")
	}
	out.Name = in.Name
	switch v := strings.TrimSpace(string(in.Value)); v {
	case "", "null":
	case "true", "false":
		f := 0.0
		if v == "true" {
			f = 1
		}
		out.Value, out.IsBool = &f, true
	default:
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) || v[0] == '"' {
			return out, errors.New("value must be a finite number or a boolean")
		}
		out.Value = &f
	}
	if in.Label != nil {
		if *in.Label == "" || utf8.RuneCountInString(*in.Label) > maxLabel {
			return out, fmt.Errorf("label must be 1 to %d characters", maxLabel)
		}
		out.Label = *in.Label
	}
	if out.Value == nil && out.Label == "" {
		return out, errors.New("give a value, a label, or both")
	}
	if utf8.RuneCountInString(in.Explanation) > maxExplanation {
		return out, fmt.Errorf("explanation must be at most %d characters", maxExplanation)
	}
	out.Explanation = in.Explanation
	switch in.Source {
	case "":
		out.Source = "code"
	case "code", "human", "llm":
		out.Source = in.Source
	default:
		return out, errors.New("source must be code, human or llm")
	}
	return out, nil
}

// putScores serves POST /v1/scores: one score or {"scores": [...]}, all
// stored or none.
func (h *handlers) putScores(w http.ResponseWriter, r *http.Request) {
	items, batch, status, err := readScoreBody(w, r)
	if err != nil {
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	at := func(i int) int {
		if batch {
			return i
		}
		return -1
	}
	scores := make([]store.ScoreWrite, len(items))
	for i, raw := range items {
		var in scoreIn
		if err := decodeStrict(raw, &in); err != nil {
			writeBad(w, &badRequest{at(i), err.Error()})
			return
		}
		if scores[i], err = in.validate(); err != nil {
			writeBad(w, &badRequest{at(i), err.Error()})
			return
		}
	}
	err = h.store.PutScores(r.Context(), scores, time.Now().UnixNano())
	var kind *store.KindConflictError
	if errors.As(err, &kind) {
		writeBad(w, &badRequest{at(kind.Index), kind.Error()})
		return
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"stored": len(scores)})
}

// scoreKey is the body of DELETE /v1/scores.
type scoreKey struct {
	TraceID      string `json:"trace_id"`
	SpanID       string `json:"span_id"`
	ExperimentID string `json:"experiment_id"`
	SessionID    string `json:"session_id"`
	Name         string `json:"name"`
}

func (h *handlers) deleteScore(w http.ResponseWriter, r *http.Request) {
	items, batch, status, err := readScoreBody(w, r)
	if err == nil && batch {
		status, err = http.StatusBadRequest, errors.New("delete one score at a time")
	}
	if err != nil {
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	var k scoreKey
	if err := decodeStrict(items[0], &k); err != nil {
		writeBad(w, &badRequest{-1, err.Error()})
		return
	}
	in := scoreIn{TraceID: k.TraceID, SpanID: k.SpanID, ExperimentID: k.ExperimentID, SessionID: k.SessionID}
	scope, target, spanID, err := in.target()
	if err != nil {
		writeBad(w, &badRequest{-1, err.Error()})
		return
	}
	if !store.ValidScoreName(k.Name) {
		writeBad(w, &badRequest{-1, "name must be 1 to 64 letters, digits, '_', '-' or '.'"})
		return
	}
	found, err := h.store.DeleteScore(r.Context(), scope, target, spanID, k.Name)
	if err != nil {
		h.fail(w, err)
		return
	}
	if !found {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "score not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted": 1})
}

// scoreFilter reads the score filter of the trace list: score=<name> and at
// most one of lt, lte, gt, gte, eq (a number, or true/false) or label.
func scoreFilter(q url.Values) (*store.ScoreFilter, error) {
	name := q.Get("score")
	if name == "" {
		return nil, nil
	}
	f := &store.ScoreFilter{Name: name}
	n := 0
	for _, op := range []string{"lt", "lte", "gt", "gte", "eq", "label"} {
		v, ok := q[op]
		if !ok {
			continue
		}
		n++
		switch {
		case op == "label":
			f.Op, f.Label = "label", v[0]
		case op == "eq" && (v[0] == "true" || v[0] == "false"):
			f.Op, f.Bool = "is", v[0] == "true"
		default:
			x, err := strconv.ParseFloat(v[0], 64)
			if err != nil || math.IsInf(x, 0) || math.IsNaN(x) {
				return nil, fmt.Errorf("%s must be a number", op)
			}
			f.Op, f.Number = op, x
		}
	}
	if n > 1 {
		return nil, errors.New("give one score condition: lt, lte, gt, gte, eq or label")
	}
	return f, nil
}

func (h *handlers) listScores(w http.ResponseWriter, r *http.Request) {
	f, rng, err := statsWindow(r.URL.Query())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	scores, err := h.store.ScoreSummaries(r.Context(), f)
	if err != nil {
		h.fail(w, err)
		return
	}
	// With none in the window, the page tells "none yet" from "none in this window".
	has := len(scores) > 0
	if !has {
		if has, err = h.store.HasScores(r.Context(), f.Service); err != nil {
			h.fail(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"range": rng, "bucket_ns": f.BucketNs, "scores": scores, "has_scores": has})
}

func (h *handlers) getScore(w http.ResponseWriter, r *http.Request) {
	f, rng, err := statsWindow(r.URL.Query())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	d, err := h.store.GetScoreDetail(r.Context(), f, r.PathValue("name"))
	if errors.Is(err, store.ErrNoScores) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no scores of that name in this window"})
		return
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Range    string `json:"range"`
		BucketNs int64  `json:"bucket_ns"`
		*store.ScoreDetail
	}{rng, f.BucketNs, d})
}

func (h *handlers) setDirection(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !store.ValidScoreName(name) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad score name"})
		return
	}
	var body struct {
		Direction string `json:"direction"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "body must be {\"direction\": ...}"})
		return
	}
	switch body.Direction {
	case store.DirectionHigher, store.DirectionLower, store.DirectionNone:
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "direction must be higher, lower or none"})
		return
	}
	if err := h.store.SetScoreDirection(r.Context(), name, body.Direction); err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"direction": body.Direction})
}
