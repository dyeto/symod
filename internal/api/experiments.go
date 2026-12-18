package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"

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
	d, err := h.store.GetExperiment(r.Context(), r.PathValue("name"))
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
	c, err := h.store.CompareExperiments(r.Context(), a, b)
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
