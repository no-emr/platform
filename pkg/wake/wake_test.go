package wake

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	cloudtasks "google.golang.org/api/cloudtasks/v2"
	"google.golang.org/api/option"

	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/logger"
)

func init() { _ = logger.Initialize("production") }

const queue = "projects/p/locations/europe-west1/queues/noemr-wake"

// fakeTasks records CreateTask calls and answers with status
type fakeTasks struct {
	mu     sync.Mutex
	tasks  []*cloudtasks.Task
	paths  []string
	status int
}

func (f *fakeTasks) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req cloudtasks.CreateTaskRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths = append(f.paths, r.URL.Path)
	f.tasks = append(f.tasks, req.Task)
	if f.status != 0 && f.status != 200 {
		w.WriteHeader(f.status)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": f.status, "message": http.StatusText(f.status)}})
		return
	}
	_ = json.NewEncoder(w).Encode(req.Task)
}

func newTasks(t *testing.T, f *fakeTasks, now time.Time) *Tasks {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	w, err := New(context.Background(), config.WakeConfig{Queue: queue, ServiceAccount: "noemr@p.iam.gserviceaccount.com",
		ProcessorURL: "https://processor.example/", DispatcherURL: "https://dispatcher.example", Window: 5 * time.Second},
		option.WithEndpoint(srv.URL), option.WithoutAuthentication())
	if err != nil {
		t.Fatal(err)
	}
	tw := w.(*Tasks)
	tw.now = func() time.Time { return now }
	return tw
}

func TestWakeCreatesOneTaskPerWindow(t *testing.T) {
	f := &fakeTasks{}
	now := time.Unix(1767225602, 0) // 2s into a 5s window
	w := newTasks(t, f, now)
	w.Wake(context.Background(), Processor)
	w.Wake(context.Background(), Processor) // same window: no call
	w.Wake(context.Background(), Dispatcher)
	if len(f.tasks) != 2 {
		t.Fatalf("tasks = %d", len(f.tasks))
	}
	task := f.tasks[0]
	if !strings.HasSuffix(f.paths[0], "/v2/"+queue+"/tasks") {
		t.Errorf("path = %s", f.paths[0])
	}
	if !strings.HasPrefix(task.Name, queue+"/tasks/") || !strings.HasSuffix(task.Name, "-processor-353445120") {
		t.Errorf("name = %s", task.Name)
	}
	if task.ScheduleTime != "2026-01-01T00:00:05Z" {
		t.Errorf("schedule = %s (the window's end)", task.ScheduleTime)
	}
	h := task.HttpRequest
	if h.Url != "https://processor.example/drain" || h.HttpMethod != "POST" || h.OidcToken.Audience != "https://processor.example" ||
		h.OidcToken.ServiceAccountEmail != "noemr@p.iam.gserviceaccount.com" {
		t.Errorf("request = %+v %+v", h, h.OidcToken)
	}
	// The next window wakes again
	w.now = func() time.Time { return now.Add(5 * time.Second) }
	w.Wake(context.Background(), Processor)
	if len(f.tasks) != 3 {
		t.Errorf("next window: tasks = %d", len(f.tasks))
	}
}

func TestWakeConflictIsNotAFailure(t *testing.T) {
	f := &fakeTasks{status: http.StatusConflict}
	w := newTasks(t, f, time.Unix(1767225602, 0))
	w.Wake(context.Background(), Processor)
	w.Wake(context.Background(), Processor)
	if len(f.tasks) != 1 {
		t.Errorf("another instance's task for the window was treated as a failure: %d calls", len(f.tasks))
	}
}

func TestWakeFailureIsRetriedNextCall(t *testing.T) {
	f := &fakeTasks{status: http.StatusInternalServerError}
	w := newTasks(t, f, time.Unix(1767225602, 0))
	w.Wake(context.Background(), Processor)
	w.Wake(context.Background(), Processor)
	if len(f.tasks) != 2 {
		t.Errorf("a failed wake was not tried again: %d calls", len(f.tasks))
	}
}

type fakePublisher struct{ topics []string }

func (p *fakePublisher) Publish(_ context.Context, topic string, _, _ []byte) error {
	p.topics = append(p.topics, topic)
	return nil
}
func (p *fakePublisher) PublishBatch(_ context.Context, topic string, _ []bus.Message) error {
	p.topics = append(p.topics, topic)
	return nil
}
func (p *fakePublisher) Close() error { return nil }

type recordingWaker struct{ woken []string }

func (r *recordingWaker) Wake(_ context.Context, worker string) { r.woken = append(r.woken, worker) }

func TestPublisherWakesByTopic(t *testing.T) {
	inner, w := &fakePublisher{}, &recordingWaker{}
	p := Publisher(inner, w)
	_ = p.Publish(context.Background(), bus.TopicProcessing, nil, nil)
	_ = p.PublishBatch(context.Background(), bus.TopicEvents, nil)
	_ = p.Publish(context.Background(), bus.TopicDeadLetter, nil, nil)
	if strings.Join(w.woken, ",") != "processor,dispatcher" || len(inner.topics) != 3 {
		t.Errorf("woken %v, published %v", w.woken, inner.topics)
	}
	if Publisher(inner, Nop{}) != bus.Publisher(inner) {
		t.Error("Nop should leave the publisher as it is")
	}
}

func TestAfterWrites(t *testing.T) {
	w := &recordingWaker{}
	h := AfterWrites(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			rw.WriteHeader(http.StatusBadRequest)
		}
	}), w, Dispatcher)
	for _, c := range []struct{ method, path string }{{"GET", "/"}, {"POST", "/fail"}, {"POST", "/ok"}, {"DELETE", "/ok"}} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(c.method, c.path, nil))
	}
	if len(w.woken) != 2 {
		t.Errorf("woken %d times, want 2 (POST and DELETE that succeeded)", len(w.woken))
	}
}

func TestNewNeedsAQueuePath(t *testing.T) {
	if w, err := New(context.Background(), config.WakeConfig{}); err != nil || w != (Nop{}) {
		t.Errorf("no queue = %v, %v", w, err)
	}
	if _, err := New(context.Background(), config.WakeConfig{Queue: "noemr-wake"}); err == nil {
		t.Error("a bare queue name was accepted")
	}
}
