package api

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dyeto/symod/internal/ingest"
	"github.com/dyeto/symod/internal/store"
)

// maxMetadata caps the metadata of an experiment run, as JSON.
const maxMetadata = 64 << 10

func (h *handlers) listExperiments(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	exps, next, err := h.store.ListExperiments(r.Context(), store.ExperimentFilter{
		Service: q.Get("service"),
		Name:    q.Get("name"),
		Limit:   limit,
		Cursor:  q.Get("cursor"),
	})
	if errors.Is(err, store.ErrBadCursor) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"experiments": exps, "next_cursor": next})
}

func (h *handlers) experimentNames(w http.ResponseWriter, r *http.Request) {
	names, err := h.store.ExperimentNames(r.Context(), r.URL.Query().Get("service"))
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"names": names})
}

// getExperiment serves /api/experiments/{id...}: an ID taken from a name may hold slashes.
func (h *handlers) getExperiment(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sort := q.Get("sort")
	switch {
	case sort == "", sort == "item", sort == "duration", sort == "cost", sort == "status",
		strings.HasPrefix(sort, "score:") && len(sort) > len("score:"):
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "sort must be item, duration, cost, status or score:<name>"})
		return
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	d, err := h.store.GetExperiment(r.Context(), r.PathValue("id"), store.ItemOptions{
		Sort: sort, Desc: q.Get("desc") == "1", Limit: limit, Query: q.Get("q"),
	})
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "experiment not found"})
		return
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (h *handlers) compareExperiments(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a, b := q.Get("a"), q.Get("b")
	if a == "" || b == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a and b are required"})
		return
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	onlyLimit, _ := strconv.Atoi(q.Get("only_limit"))
	sort := q.Get("sort")
	switch {
	case sort == "", sort == "worse", sort == "better", sort == "cost", sort == "duration", sort == "item",
		strings.HasPrefix(sort, "score:") && len(sort) > len("score:"):
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "sort must be worse, better, item, cost, duration or score:<name>"})
		return
	}
	c, err := h.store.CompareExperiments(r.Context(), a, b, store.CompareOptions{
		Sort: sort, Reverse: q.Get("reverse") == "1", Limit: limit, OnlyLimit: onlyLimit, Query: q.Get("q"),
	})
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "experiment not found"})
		return
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// deleteExperiment deletes a run with its traces and scores. Viewers are
// refused by internal/auth.
func (h *handlers) deleteExperiment(w http.ResponseWriter, r *http.Request) {
	n, err := h.store.DeleteExperiment(r.Context(), r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "experiment not found"})
		return
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted_traces": n})
}

// experimentIn is the body of PUT /v1/experiments/{id}.
type experimentIn struct {
	Name     string          `json:"name"`
	Service  string          `json:"service"`
	Metadata json.RawMessage `json:"metadata"`
	Ended    bool            `json:"ended"`
}

// putExperiment creates or updates a run, from the user's code with an API key.
func (h *handlers) putExperiment(w http.ResponseWriter, r *http.Request) {
	bad := func(msg string) { writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg}) }
	id := strings.TrimSpace(r.PathValue("id"))
	switch {
	case id == "" || utf8.RuneCountInString(id) > ingest.MaxExperimentField:
		bad("the experiment ID must have 1 to 200 characters")
		return
	case id == ingest.ReservedExperimentID:
		bad(`"compare" cannot be an experiment ID`)
		return
	}
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "send JSON with Content-Type: application/json"})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxScoreBody))
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request larger than 1 MB"})
		return
	}
	if err != nil {
		bad("cannot read body")
		return
	}
	var in experimentIn
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		if f, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
			bad("unknown field " + f)
			return
		}
		bad("body must be a JSON object with name, and optionally service, metadata and ended")
		return
	}
	in.Name, in.Service = strings.TrimSpace(in.Name), strings.TrimSpace(in.Service)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > ingest.MaxExperimentField {
		bad("name must have 1 to 200 characters")
		return
	}
	if utf8.RuneCountInString(in.Service) > ingest.MaxExperimentField {
		bad("service must be at most 200 characters")
		return
	}
	var meta []byte
	if m := bytes.TrimSpace(in.Metadata); len(m) > 0 && !bytes.Equal(m, []byte("null")) {
		var obj map[string]json.RawMessage
		if json.Unmarshal(m, &obj) != nil {
			bad("metadata must be a JSON object")
			return
		}
		var buf bytes.Buffer
		if err := json.Compact(&buf, m); err != nil || buf.Len() > maxMetadata {
			bad("metadata must be at most 64 KB")
			return
		}
		meta = buf.Bytes()
	}
	if err := h.store.PutExperiment(r.Context(), store.ExperimentPut{
		ID: id, Name: in.Name, Service: in.Service, Metadata: meta, Ended: in.Ended, NowNs: time.Now().UnixNano(),
	}); err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id})
}
