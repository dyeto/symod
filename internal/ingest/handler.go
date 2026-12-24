package ingest

import (
	"compress/gzip"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/dyeto/symod/internal/model"
)

// MaxRequestBytes is the largest accepted OTLP request, before and after decompression.
const MaxRequestBytes = 10 << 20

// Sink receives converted spans. It must not block for long.
type Sink interface {
	Enqueue(spans []model.Span) error
}

// Handler serves POST /v1/traces.
func Handler(sink Sink, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enc, err := EncodingFor(r.Header.Get("Content-Type"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnsupportedMediaType)
			return
		}
		body, status, err := readBody(w, r)
		if err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		req, err := Decode(body, enc)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		spans := Convert(req)
		for _, sp := range spans {
			if RefusedExperiment(sp) {
				log.Warn(`experiment ID "compare" is reserved: span stored outside any experiment`, "trace_id", sp.TraceID)
			}
		}
		if len(spans) > 0 {
			if err := sink.Enqueue(spans); err != nil {
				log.Warn("ingest queue full, rejecting export", "spans", len(spans))
				w.Header().Set("Retry-After", "1")
				http.Error(w, "busy, retry later", http.StatusServiceUnavailable)
				return
			}
		}
		resp, ct := EncodeResponse(enc)
		w.Header().Set("Content-Type", ct)
		w.Write(resp)
	})
}

func readBody(w http.ResponseWriter, r *http.Request) ([]byte, int, error) {
	var rd io.Reader = http.MaxBytesReader(w, r.Body, MaxRequestBytes)
	switch r.Header.Get("Content-Encoding") {
	case "", "identity":
	case "gzip":
		gz, err := gzip.NewReader(rd)
		if err != nil {
			return nil, http.StatusBadRequest, errors.New("bad gzip body")
		}
		defer gz.Close()
		rd = io.LimitReader(gz, MaxRequestBytes+1)
	default:
		return nil, http.StatusUnsupportedMediaType, errors.New("unsupported content encoding")
	}
	body, err := io.ReadAll(rd)
	var maxErr *http.MaxBytesError
	switch {
	case errors.As(err, &maxErr) || len(body) > MaxRequestBytes:
		return nil, http.StatusRequestEntityTooLarge, errors.New("request larger than 10 MB")
	case err != nil:
		return nil, http.StatusBadRequest, errors.New("cannot read body")
	}
	return body, 0, nil
}
