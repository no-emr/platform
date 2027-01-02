package worker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/no-emr/platform/pkg/logger"
)

func init() { _ = logger.Initialize("production") }

func post(t *testing.T, h http.Handler) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/drain", nil))
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body
}

func TestDrainReportsCounts(t *testing.T) {
	h := Handler(func(context.Context) (map[string]int, error) { return map[string]int{"documents": 2}, nil }, time.Minute, false)
	code, body := post(t, h)
	if code != 200 || body["counts"].(map[string]any)["documents"].(float64) != 2 {
		t.Fatalf("%d %v", code, body)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/drain", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /drain = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != 200 {
		t.Errorf("health = %d", rec.Code)
	}
}

func TestDrainFailureHidesError(t *testing.T) {
	h := Handler(func(context.Context) (map[string]int, error) {
		return map[string]int{"events": 1}, errors.New("patient Jane Doe: boom")
	}, time.Minute, false)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/drain", nil))
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "Jane") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

// A call during a serial drain returns at once and makes the running drain
// pass again, so work queued meanwhile is not left for the next schedule
func TestSerialDrainPassesAgain(t *testing.T) {
	var passes atomic.Int32
	release := make(chan struct{})
	h := Handler(func(context.Context) (map[string]int, error) {
		if passes.Add(1) == 1 {
			<-release
		}
		return map[string]int{"events": 1}, nil
	}, time.Minute, true)
	done := make(chan map[string]any)
	go func() { _, b := post(t, h); done <- b }()
	for passes.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	if code, body := post(t, h); code != http.StatusAccepted || body["status"] != "draining" {
		t.Fatalf("second call = %d %v", code, body)
	}
	close(release)
	body := <-done
	if passes.Load() != 2 || body["counts"].(map[string]any)["events"].(float64) != 2 {
		t.Fatalf("passes %d, %v", passes.Load(), body)
	}
}

func TestBudgetEndsDrain(t *testing.T) {
	h := Handler(func(ctx context.Context) (map[string]int, error) {
		<-ctx.Done()
		return nil, nil
	}, 20*time.Millisecond, false)
	start := time.Now()
	if code, _ := post(t, h); code != 200 || time.Since(start) > time.Second {
		t.Fatalf("code %d after %v", code, time.Since(start))
	}
}
