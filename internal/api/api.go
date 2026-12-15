// Package api serves symod's REST API for the UI.
package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/dyeto/symod/internal/model"
	"github.com/dyeto/symod/internal/store"
)

// Register adds the API routes to mux.
func Register(mux *http.ServeMux, s *store.Store, log *slog.Logger) {
	h := &handlers{store: s, log: log}
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/traces", h.listTraces)
	mux.HandleFunc("GET /api/traces/{id}", h.getTrace)
	mux.HandleFunc("GET /api/services", h.listServices)
}

type handlers struct {
	store *store.Store
	log   *slog.Logger
}

func (h *handlers) listTraces(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	traces, next, err := h.store.ListTraces(r.Context(), store.ListFilter{
		Service: q.Get("service"),
		Status:  q.Get("status"),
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
	writeJSON(w, http.StatusOK, map[string]any{"traces": traces, "next_cursor": next})
}

func (h *handlers) getTrace(w http.ResponseWriter, r *http.Request) {
	trace, spans, err := h.store.GetTrace(r.Context(), r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "trace not found"})
		return
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Trace *store.TraceSummary `json:"trace"`
		Spans []model.Span        `json:"spans"`
	}{trace, spans})
}

func (h *handlers) listServices(w http.ResponseWriter, r *http.Request) {
	services, err := h.store.ListServices(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"services": services})
}

func (h *handlers) fail(w http.ResponseWriter, err error) {
	h.log.Error("api", "err", err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
