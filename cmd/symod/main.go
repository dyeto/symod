// Command symod is a lightweight LLM and tool-call tracing server.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/dyeto/symod/internal/api"
	"github.com/dyeto/symod/internal/ingest"
	"github.com/dyeto/symod/internal/pricing"
	"github.com/dyeto/symod/internal/store"
	"github.com/dyeto/symod/web"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("symod stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	port := env("SYMOD_PORT", "8338")
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("invalid SYMOD_PORT %q", port)
	}
	// Listen on localhost by default: there is no auth yet. Docker sets SYMOD_HOST=0.0.0.0.
	host := env("SYMOD_HOST", "127.0.0.1")
	dbPath := env("SYMOD_DB", "./symod.db")
	if path := os.Getenv("SYMOD_PRICES"); path != "" {
		n, err := pricing.LoadFile(path)
		if err != nil {
			return fmt.Errorf("SYMOD_PRICES: %w", err)
		}
		log.Info("loaded prices", "file", path, "models", n)
	}

	st, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer st.Close()
	if n, err := st.Reprice(context.Background(), func(m string, in, out, cr, cw int64) (float64, bool) {
		return pricing.Cost(m, pricing.Usage{Input: in, Output: out, CacheRead: cr, CacheWrite: cw})
	}); err != nil {
		return fmt.Errorf("reprice: %w", err)
	} else if n > 0 {
		log.Info("priced stored spans", "spans", n)
	}
	writer := store.NewWriter(st, log, 500*time.Millisecond, 1000)

	mux := http.NewServeMux()
	ingestHandler := cors(ingest.Handler(writer, log))
	mux.Handle("POST /v1/traces", ingestHandler)
	mux.Handle("OPTIONS /v1/traces", ingestHandler)
	api.Register(mux, st, log)
	mux.Handle("/", web.Handler())

	srv := &http.Server{
		Addr:              net.JoinHostPort(host, port),
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errc := make(chan error, 1)
	go func() {
		log.Info("symod listening", "url", "http://localhost:"+port, "db", dbPath)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		writer.Close()
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = srv.Shutdown(shutdownCtx)
	writer.Close() // after the server stops, so no Enqueue runs after Close
	return err
}

// cors lets browser-based OTLP exporters send traces. It is only applied to
// ingest: the API has no auth, so it must not be readable from other origins.
func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Encoding")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
