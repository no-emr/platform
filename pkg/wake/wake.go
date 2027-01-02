// Package wake asks a worker running in drain mode (NOEMR_WORKER_MODE=drain)
// to work: a Cloud Tasks task that calls the worker's POST /drain with an
// OIDC token, so the worker can scale to zero between calls.
//
// Wakes are grouped: at most one task per worker per window, scheduled at
// the window's end, so everything queued in the window is drained by it. A
// lost wake is covered by the scheduled drain (Cloud Scheduler, every minute).
package wake

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
	cloudtasks "google.golang.org/api/cloudtasks/v2"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"

	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/logger"
)

// Workers a service can wake
const (
	Processor  = "processor"
	Dispatcher = "dispatcher"
)

// dispatchDeadline is how long Cloud Tasks waits for one drain
const dispatchDeadline = 15 * time.Minute

// Waker wakes a worker. It never fails the caller: a failed wake is logged
// and the scheduled drain picks the work up.
type Waker interface {
	Wake(ctx context.Context, worker string)
}

// Nop does nothing: workers that poll need no waking
type Nop struct{}

func (Nop) Wake(context.Context, string) {}

// New returns the waker cfg describes: Cloud Tasks when NOEMR_WAKE_QUEUE is
// set, otherwise Nop
func New(ctx context.Context, cfg config.WakeConfig, opts ...option.ClientOption) (Waker, error) {
	if cfg.Queue == "" {
		return Nop{}, nil
	}
	if !strings.HasPrefix(cfg.Queue, "projects/") || !strings.Contains(cfg.Queue, "/queues/") {
		return nil, errors.New("NOEMR_WAKE_QUEUE must be projects/<project>/locations/<region>/queues/<queue>")
	}
	svc, err := cloudtasks.NewService(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("cloud tasks: %w", err)
	}
	window := cfg.Window
	if window <= 0 {
		window = 5 * time.Second
	}
	return &Tasks{
		tasks: svc.Projects.Locations.Queues.Tasks, queue: cfg.Queue, account: cfg.ServiceAccount,
		urls:   map[string]string{Processor: strings.TrimRight(cfg.ProcessorURL, "/"), Dispatcher: strings.TrimRight(cfg.DispatcherURL, "/")},
		window: window, now: time.Now, sent: map[string]int64{},
	}, nil
}

// Tasks wakes workers with Cloud Tasks
type Tasks struct {
	tasks   *cloudtasks.ProjectsLocationsQueuesTasksService
	queue   string
	account string
	urls    map[string]string
	window  time.Duration
	now     func() time.Time

	mu   sync.Mutex
	sent map[string]int64 // worker -> last window this instance created a task for
}

// Wake creates the worker's task for the current window, once
func (t *Tasks) Wake(ctx context.Context, worker string) {
	url := t.urls[worker]
	if url == "" {
		return
	}
	slot := t.now().UnixNano() / int64(t.window)
	t.mu.Lock()
	if t.sent[worker] == slot {
		t.mu.Unlock()
		return
	}
	t.sent[worker] = slot
	t.mu.Unlock()

	// One name per worker and window: other instances' tasks for it collide
	// (409) instead of adding a drain. The hash prefix spreads names, as
	// Cloud Tasks advises for named tasks.
	id := fmt.Sprintf("%s-%d", worker, slot)
	sum := sha256.Sum256([]byte(id))
	task := &cloudtasks.Task{
		Name:             fmt.Sprintf("%s/tasks/%s-%s", t.queue, hex.EncodeToString(sum[:4]), id),
		ScheduleTime:     time.Unix(0, (slot+1)*int64(t.window)).UTC().Format(time.RFC3339Nano),
		DispatchDeadline: fmt.Sprintf("%ds", int(dispatchDeadline.Seconds())),
		HttpRequest: &cloudtasks.HttpRequest{
			Url: url + "/drain", HttpMethod: http.MethodPost,
			OidcToken: &cloudtasks.OidcToken{ServiceAccountEmail: t.account, Audience: url},
		},
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err := t.tasks.Create(t.queue, &cloudtasks.CreateTaskRequest{Task: task}).Context(ctx).Do()
	var gerr *googleapi.Error
	if err != nil && !(errors.As(err, &gerr) && gerr.Code == http.StatusConflict) {
		t.mu.Lock()
		if t.sent[worker] == slot {
			delete(t.sent, worker) // let the next call try again
		}
		t.mu.Unlock()
		logger.WarnCtx(ctx, "waking a worker failed; the scheduled drain will pick the work up",
			zap.String("worker", worker), zap.Error(err))
	}
}

// Publisher wakes the processor after a message is queued for it
func Publisher(p bus.Publisher, w Waker) bus.Publisher {
	if _, nop := w.(Nop); nop {
		return p
	}
	return &publisher{Publisher: p, waker: w}
}

type publisher struct {
	bus.Publisher
	waker Waker
}

func (p *publisher) Publish(ctx context.Context, topic string, key, value []byte) error {
	if err := p.Publisher.Publish(ctx, topic, key, value); err != nil {
		return err
	}
	p.wakeFor(ctx, topic)
	return nil
}

func (p *publisher) PublishBatch(ctx context.Context, topic string, msgs []bus.Message) error {
	if err := p.Publisher.PublishBatch(ctx, topic, msgs); err != nil {
		return err
	}
	p.wakeFor(ctx, topic)
	return nil
}

func (p *publisher) wakeFor(ctx context.Context, topic string) {
	switch topic {
	case bus.TopicProcessing:
		p.waker.Wake(ctx, Processor)
	case bus.TopicEvents:
		p.waker.Wake(ctx, Dispatcher)
	}
}

// AfterWrites wakes worker after a request that may have written, so the
// events it recorded (the outbox) go out without waiting for the scheduled
// drain: any method but GET, HEAD and OPTIONS that did not fail
func AfterWrites(h http.Handler, w Waker, worker string) http.Handler {
	if _, nop := w.(Nop); nop {
		return h
	}
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: rw, status: http.StatusOK}
		h.ServeHTTP(rec, r)
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			return
		}
		if rec.status < 400 {
			w.Wake(r.Context(), worker)
		}
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Flush keeps streaming responses (MCP) streaming
func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the connection
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }
