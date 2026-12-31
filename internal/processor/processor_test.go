package processor

import (
	"context"
	"errors"
	"testing"

	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/events"
	"github.com/no-emr/platform/pkg/models"
	"github.com/no-emr/platform/pkg/storage"
)

type fakeArtifacts struct{ err error }

func (f fakeArtifacts) Get(context.Context, string, string) ([]byte, error) {
	if f.err != nil {
		return nil, f.err
	}
	return []byte("png"), nil
}

type fakeExtractor struct{ res *Result }

func (f *fakeExtractor) Process(context.Context, *models.DocumentJob, []byte) (*Result, error) {
	return f.res, nil
}

type fakeFailures struct {
	logs []ingest.ExtractionLog
	err  error
}

func (f *fakeFailures) RecordFailure(_ context.Context, l ingest.ExtractionLog) error {
	f.logs = append(f.logs, l)
	return f.err
}

type published struct {
	topic string
	key   []byte
	value []byte
}

type fakePublisher struct {
	msgs []published
	err  error
}

func (f *fakePublisher) Publish(_ context.Context, topic string, key, value []byte) error {
	if f.err != nil {
		return f.err
	}
	f.msgs = append(f.msgs, published{topic, key, value})
	return nil
}
func (f *fakePublisher) PublishBatch(context.Context, string, []bus.Message) error { return nil }
func (f *fakePublisher) Close() error                                              { return nil }

func jobMessage(t *testing.T) bus.Message {
	t.Helper()
	data, err := docJob().ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	return bus.Message{Value: data}
}

func TestHandleMessage_PublishesExtractionCompleted(t *testing.T) {
	pub := &fakePublisher{}
	ex := &fakeExtractor{res: &Result{SourceType: "prescription_image", Status: "completed", FactsExtracted: 1, FactsStored: 1,
		FactIDs: []string{"f1"}}}
	p := New(fakeArtifacts{}, ex, &fakeFailures{}, pub, bus.TopicEvents)

	if err := p.HandleMessage(context.Background(), jobMessage(t)); err != nil {
		t.Fatal(err)
	}
	if len(pub.msgs) != 1 || pub.msgs[0].topic != bus.TopicEvents || string(pub.msgs[0].key) != "src-1" {
		t.Fatalf("published = %+v", pub.msgs)
	}
	e, err := events.DecodeExtractionCompleted(pub.msgs[0].value)
	if err != nil {
		t.Fatal(err)
	}
	if e.TenantID != "tenant-1" || e.PatientID != "patient-1" || e.ClientRef != "ref-1" || e.Status != "completed" ||
		e.FactIDs[0] != "f1" || e.EventID == "" {
		t.Errorf("event = %+v", e)
	}
}

func TestHandleMessage_DeletedTenantIsDropped(t *testing.T) {
	pub := &fakePublisher{}
	p := New(fakeArtifacts{err: storage.ErrNotFound}, &fakeExtractor{}, &fakeFailures{err: ingest.ErrNotFound}, pub, bus.TopicEvents)
	if err := p.HandleMessage(context.Background(), jobMessage(t)); err != nil || len(pub.msgs) != 0 {
		t.Errorf("job of a deleted document: err=%v events=%d", err, len(pub.msgs))
	}
}

func TestHandleMessage_MissingArtifactIsAFailedEvent(t *testing.T) {
	pub := &fakePublisher{}
	failures := &fakeFailures{}
	p := New(fakeArtifacts{err: storage.ErrNotFound}, &fakeExtractor{}, failures, pub, bus.TopicEvents)

	if err := p.HandleMessage(context.Background(), jobMessage(t)); err != nil {
		t.Fatal(err)
	}
	e, err := events.DecodeExtractionCompleted(pub.msgs[0].value)
	if err != nil || e.Status != events.StatusFailed || len(failures.logs) != 1 {
		t.Errorf("event = %+v, err = %v, failures = %d", e, err, len(failures.logs))
	}
}

func TestHandleMessage_RetriesTransientFailures(t *testing.T) {
	ex := &fakeExtractor{res: &Result{Status: "completed"}}
	if err := New(fakeArtifacts{err: errors.New("disk")}, ex, &fakeFailures{}, &fakePublisher{}, bus.TopicEvents).
		HandleMessage(context.Background(), jobMessage(t)); err == nil || bus.IsPermanent(err) {
		t.Error("storage error must be retried")
	}
	if err := New(fakeArtifacts{}, ex, &fakeFailures{}, &fakePublisher{err: errors.New("bus")}, bus.TopicEvents).
		HandleMessage(context.Background(), jobMessage(t)); err == nil || bus.IsPermanent(err) {
		t.Error("publish error must be retried")
	}
	for _, value := range []string{"{", "123|poison", `{"source_id":"src-1"}`} {
		if err := New(fakeArtifacts{}, ex, &fakeFailures{}, &fakePublisher{}, bus.TopicEvents).
			HandleMessage(context.Background(), bus.Message{Value: []byte(value)}); !bus.IsPermanent(err) {
			t.Errorf("malformed job %q: err = %v, want a permanent error", value, err)
		}
	}
}
