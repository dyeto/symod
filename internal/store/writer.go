package store

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/dyeto/symod/internal/model"
)

// ErrQueueFull is returned by Enqueue when the writer is too far behind.
var ErrQueueFull = errors.New("write queue full")

// Writer batches spans and writes them to the store in the background,
// so ingest requests never wait on disk.
type Writer struct {
	store    *Store
	log      *slog.Logger
	in       chan []model.Span
	flush    chan chan struct{}
	done     chan struct{}
	maxBatch int
	interval time.Duration
}

// NewWriter starts a writer that flushes every interval or every maxBatch spans.
func NewWriter(s *Store, log *slog.Logger, interval time.Duration, maxBatch int) *Writer {
	w := &Writer{
		store:    s,
		log:      log,
		in:       make(chan []model.Span, 256),
		flush:    make(chan chan struct{}),
		done:     make(chan struct{}),
		maxBatch: maxBatch,
		interval: interval,
	}
	go w.run()
	return w
}

// Enqueue queues spans for writing. It waits briefly if the queue is full,
// then gives up with ErrQueueFull so the client can retry.
func (w *Writer) Enqueue(spans []model.Span) error {
	select {
	case w.in <- spans:
		return nil
	case <-time.After(2 * time.Second):
		return ErrQueueFull
	}
}

// Flush writes everything queued so far and waits for it to be committed.
func (w *Writer) Flush() {
	ack := make(chan struct{})
	w.flush <- ack
	<-ack
}

// Close writes what is queued and stops the writer. Enqueue must not be called after Close.
func (w *Writer) Close() {
	close(w.in)
	<-w.done
}

func (w *Writer) run() {
	defer close(w.done)
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	var batch []model.Span
	write := func() {
		if len(batch) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := w.store.Insert(ctx, batch, time.Now().UnixNano()); err != nil {
			w.log.Error("write spans", "spans", len(batch), "err", err)
		}
		cancel()
		batch = batch[:0]
	}
	drain := func() {
		for {
			select {
			case spans, ok := <-w.in:
				if !ok {
					return
				}
				batch = append(batch, spans...)
			default:
				return
			}
		}
	}
	for {
		select {
		case spans, ok := <-w.in:
			if !ok {
				write()
				return
			}
			batch = append(batch, spans...)
			if len(batch) >= w.maxBatch {
				write()
			}
		case ack := <-w.flush:
			drain()
			write()
			close(ack)
		case <-ticker.C:
			write()
		}
	}
}
