// Package worker serves a worker in drain mode (NOEMR_WORKER_MODE=drain):
// POST /drain works until nothing is ready, then answers with what it did,
// so the worker uses CPU only during requests (Cloud Run, scale to zero).
// Who may call /drain is the platform's job: on Cloud Run, IAM (invoker).
package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"go.uber.org/zap"

	"github.com/no-emr/platform/pkg/logger"
)

// DrainFunc handles what is ready, taking no new work after ctx ends, and
// reports counts by kind
type DrainFunc func(ctx context.Context) (map[string]int, error)

// Handler serves /health and /drain. With serial, one drain runs at a
// time: a call during a drain asks it for another pass and returns at once.
func Handler(drain DrainFunc, budget time.Duration, serial bool) http.Handler {
	d := &drainer{drain: drain, budget: budget, serial: serial}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("POST /drain", d.serve)
	return mux
}

type drainer struct {
	drain  DrainFunc
	budget time.Duration
	serial bool

	mu      sync.Mutex
	running bool
	again   bool
}

func (d *drainer) serve(w http.ResponseWriter, r *http.Request) {
	if d.serial {
		d.mu.Lock()
		if d.running {
			d.again = true
			d.mu.Unlock()
			writeJSON(w, http.StatusAccepted, map[string]any{"status": "draining"})
			return
		}
		d.running = true
		d.mu.Unlock()
		defer func() {
			d.mu.Lock()
			d.running = false
			d.mu.Unlock()
		}()
	}

	// The budget bounds new work; work in hand finishes
	ctx, cancel := context.WithTimeout(r.Context(), d.budget)
	defer cancel()
	start := time.Now()
	total := map[string]int{}
	var err error
	for {
		var counts map[string]int
		counts, err = d.drain(ctx)
		for k, n := range counts {
			total[k] += n
		}
		if err != nil || !d.takeAgain() || ctx.Err() != nil {
			break
		}
	}
	logger.Info("drained", zap.Any("counts", total), zap.Duration("took", time.Since(start)), zap.Error(err))
	if err != nil {
		// Counts only: an error may carry content
		writeJSON(w, http.StatusInternalServerError, map[string]any{"status": "failed", "counts": total})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "drained", "counts": total})
}

func (d *drainer) takeAgain() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	again := d.again
	d.again = false
	return again
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// Serve runs h on port until SIGINT or SIGTERM, then lets drains in
// progress finish for up to grace
func Serve(port int, h http.Handler, grace time.Duration) error {
	srv := &http.Server{Addr: fmt.Sprintf(":%d", port), Handler: h, ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	logger.Info("worker listening in drain mode", zap.Int("port", port))
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
