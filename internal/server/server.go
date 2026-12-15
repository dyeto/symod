// Package server wires symod's HTTP routes: ingest, API, auth and the UI.
package server

import (
	"log/slog"
	"net/http"

	"github.com/dyeto/symod/internal/api"
	"github.com/dyeto/symod/internal/auth"
	"github.com/dyeto/symod/internal/ingest"
	"github.com/dyeto/symod/internal/store"
	"github.com/dyeto/symod/web"
)

// Handler returns symod's whole HTTP handler.
func Handler(st *store.Store, w *store.Writer, a *auth.Service, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	ingestHandler := cors(ingest.Handler(w, log))
	mux.Handle("POST /v1/traces", ingestHandler)
	mux.Handle("OPTIONS /v1/traces", ingestHandler)
	api.Register(mux, st, log)
	a.Register(mux)
	mux.Handle("/", web.Handler())
	return a.Wrap(mux)
}

// cors lets browser-based OTLP exporters send traces. It is only applied to
// ingest: the API must not be readable from other origins.
func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Encoding, Authorization, X-Api-Key")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
