// Package api serves symod's REST API for the UI.
package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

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
	mux.HandleFunc("GET /api/stats", h.stats)
	mux.HandleFunc("GET /api/sessions", h.listSessions)
	mux.HandleFunc("GET /api/sessions/{id}", h.getSession)
}

// statRanges are the dashboard windows and the width of one bar in each.
var statRanges = map[string]struct{ span, bucket time.Duration }{
	"24h": {24 * time.Hour, time.Hour},
	"7d":  {7 * 24 * time.Hour, 24 * time.Hour},
	"30d": {30 * 24 * time.Hour, 24 * time.Hour},
}

// stats serves the dashboard. range is 24h, 7d or 30d; tz is the viewer's UTC
// offset in minutes (east positive), so day bars start at local midnight.
// The window ends at the end of the current bucket.
func (h *handlers) stats(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rng := q.Get("range")
	if rng == "" {
		rng = "24h"
	}
	sr, ok := statRanges[rng]
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "range must be 24h, 7d or 30d"})
		return
	}
	tz := 0
	if v := q.Get("tz"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < -14*60 || n > 14*60 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "tz must be minutes between -840 and 840"})
			return
		}
		tz = n
	}
	off := int64(tz) * int64(time.Minute)
	bucket := int64(sr.bucket)
	local := time.Now().UnixNano() + off
	to := (local/bucket+1)*bucket - off
	stats, err := h.store.GetStats(r.Context(), store.StatsFilter{
		Service:  q.Get("service"),
		FromNs:   to - int64(sr.span),
		ToNs:     to,
		BucketNs: bucket,
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Range    string `json:"range"`
		BucketNs int64  `json:"bucket_ns"`
		*store.Stats
	}{rng, bucket, stats})
}

type handlers struct {
	store *store.Store
	log   *slog.Logger
}

func (h *handlers) listTraces(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	traces, next, err := h.store.ListTraces(r.Context(), store.ListFilter{
		Service:    q.Get("service"),
		Status:     q.Get("status"),
		Tool:       q.Get("tool"),
		ToolFailed: q.Get("tool_failed") == "1",
		Limit:      limit,
		Cursor:     q.Get("cursor"),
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

func (h *handlers) listSessions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	sessions, next, err := h.store.ListSessions(r.Context(), store.SessionFilter{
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
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions, "next_cursor": next})
}

func (h *handlers) getSession(w http.ResponseWriter, r *http.Request) {
	session, turns, err := h.store.GetSession(r.Context(), r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found"})
		return
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Session *store.SessionSummary `json:"session"`
		Turns   []store.Turn          `json:"turns"`
	}{session, turns})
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
