package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/dyeto/symod/internal/store"
)

func (h *handlers) listExperiments(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	exps, next, err := h.store.ListExperiments(r.Context(), store.ExperimentFilter{
		Service: q.Get("service"),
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

// getExperiment serves /api/experiments/{name...}: the name may hold slashes.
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
	d, err := h.store.GetExperiment(r.Context(), r.PathValue("name"), store.ItemOptions{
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
