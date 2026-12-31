package kafka

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"

	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/config"
)

func TestNewProducerCompression(t *testing.T) {
	for _, c := range []struct {
		compression string
		wantErr     bool
	}{{"snappy", false}, {"gzip", false}, {"lz4", false}, {"zstd", false}, {"none", false}, {"", false}, {"invalid", true}} {
		p, err := NewProducer(config.KafkaConfig{Brokers: []string{"localhost:9092"}, Compression: c.compression})
		if (err != nil) != c.wantErr {
			t.Errorf("%q: err = %v, wantErr %v", c.compression, err, c.wantErr)
		}
		if p != nil {
			_ = p.Close()
		}
	}
}

func TestNewConsumerValidation(t *testing.T) {
	cfg := config.KafkaConfig{Brokers: []string{"localhost:9092"}}
	if _, err := NewConsumer(cfg, "", "g", 1, bus.RetryPolicy{}, nil); err == nil {
		t.Error("empty topic accepted")
	}
	if _, err := NewConsumer(cfg, "t", "", 1, bus.RetryPolicy{}, nil); err == nil {
		t.Error("empty group accepted")
	}
	c, err := NewConsumer(cfg, "t", "g", 0, bus.RetryPolicy{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.workerCount != 1 || c.retry.MaxDeliveryAttempts != 1 {
		t.Errorf("defaults: workers %d attempts %d", c.workerCount, c.retry.MaxDeliveryAttempts)
	}
	_ = c.Close()
}

func TestOffsetTrackerCommitsContiguousPrefix(t *testing.T) {
	tr := newOffsetTracker()
	for _, o := range []int64{10, 11, 13} { // offsets may have gaps
		tr.add(0, o)
	}
	if _, ok := tr.complete(0, 11); ok {
		t.Fatal("committed past unfinished offset 10")
	}
	if got, ok := tr.complete(0, 10); !ok || got != 11 {
		t.Fatalf("complete(10) = %d,%v, want 11", got, ok)
	}
	if got, ok := tr.complete(0, 13); !ok || got != 13 {
		t.Fatalf("complete(13) = %d,%v, want 13", got, ok)
	}
	// Re-read after a rebalance resets the partition
	tr.add(0, 5)
	if got, ok := tr.complete(0, 5); !ok || got != 5 {
		t.Fatalf("after reset = %d,%v, want 5", got, ok)
	}
	if _, ok := tr.complete(7, 1); ok {
		t.Fatal("unknown partition committed")
	}
}

func TestBackoff(t *testing.T) {
	p := bus.RetryPolicy{MinBackoff: time.Second, MaxBackoff: 5 * time.Second}
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 5 * time.Second, 5 * time.Second}
	for i, w := range want {
		if got := p.Backoff(i + 1); got != w {
			t.Errorf("Backoff(%d) = %v, want %v", i+1, got, w)
		}
	}
}

type fakeReader struct {
	mu        sync.Mutex
	msgs      []kafka.Message
	committed []int64
	done      chan struct{}
	want      int
}

func (r *fakeReader) FetchMessage(ctx context.Context) (kafka.Message, error) {
	r.mu.Lock()
	if len(r.msgs) > 0 {
		m := r.msgs[0]
		r.msgs = r.msgs[1:]
		r.mu.Unlock()
		return m, nil
	}
	r.mu.Unlock()
	<-ctx.Done()
	return kafka.Message{}, ctx.Err()
}

func (r *fakeReader) CommitMessages(_ context.Context, msgs ...kafka.Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range msgs {
		r.committed = append(r.committed, m.Offset)
	}
	if len(r.committed) == r.want {
		close(r.done)
	}
	return nil
}

func (r *fakeReader) Close() error { return nil }

type capture struct {
	mu   sync.Mutex
	msgs []bus.Message
	tops []string
}

func (c *capture) Publish(ctx context.Context, topic string, key, value []byte) error {
	return c.PublishBatch(ctx, topic, []bus.Message{{Key: key, Value: value}})
}
func (c *capture) PublishBatch(_ context.Context, topic string, msgs []bus.Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tops = append(c.tops, topic)
	c.msgs = append(c.msgs, msgs...)
	return nil
}
func (c *capture) Close() error { return nil }

func TestConsumerRetriesThenDeadLetters(t *testing.T) {
	r := &fakeReader{
		msgs: []kafka.Message{
			{Topic: "processing", Partition: 0, Offset: 1, Key: []byte("k"), Value: []byte("bad")},
			{Topic: "processing", Partition: 0, Offset: 2, Value: []byte("flaky")},
		},
		done: make(chan struct{}),
		want: 2,
	}
	dl := &capture{}
	c := newConsumer(r, "processing", "processor", 1, bus.RetryPolicy{MaxDeliveryAttempts: 3, MinBackoff: time.Millisecond, MaxBackoff: time.Millisecond}, dl)
	c.sleep = func(context.Context, time.Duration) error { return nil }

	var mu sync.Mutex
	attempts := map[string][]int{}
	handler := func(_ context.Context, m bus.Message) error {
		mu.Lock()
		defer mu.Unlock()
		attempts[string(m.Value)] = append(attempts[string(m.Value)], m.DeliveryAttempt)
		if string(m.Value) == "bad" || len(attempts["flaky"]) < 2 {
			return errors.New("boom")
		}
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- c.Start(ctx, handler) }()
	select {
	case <-r.done:
	case <-time.After(5 * time.Second):
		t.Fatal("offsets not committed")
	}
	cancel()
	if err := <-errc; err != nil {
		t.Fatalf("Start: %v", err)
	}

	if got := attempts["bad"]; len(got) != 3 || got[2] != 3 {
		t.Errorf("bad attempts = %v, want [1 2 3]", got)
	}
	if got := attempts["flaky"]; len(got) != 2 {
		t.Errorf("flaky attempts = %v, want 2", got)
	}
	if len(dl.msgs) != 1 || dl.tops[0] != bus.TopicDeadLetter {
		t.Fatalf("dead letters = %v on %v", dl.msgs, dl.tops)
	}
	d := dl.msgs[0]
	if string(d.Value) != "bad" || string(d.Key) != "k" || d.Attributes[bus.AttrSourceTopic] != "processing" ||
		d.Attributes[bus.AttrConsumer] != "processor" || d.Attributes[bus.AttrAttempts] != "3" {
		t.Errorf("dead letter = %+v", d)
	}
	if len(r.committed) != 2 || r.committed[0] != 1 || r.committed[1] != 2 {
		t.Errorf("committed = %v, want [1 2]", r.committed)
	}
}

// A permanent error is not retried: the message is dead-lettered after one
// attempt, without waiting, on the configured topic
func TestConsumerDeadLettersPermanentErrorsAtOnce(t *testing.T) {
	dl := &capture{}
	c := newConsumer(&fakeReader{}, "processing", "processor", 1,
		bus.RetryPolicy{MaxDeliveryAttempts: 5, MinBackoff: time.Minute, MaxBackoff: time.Minute, DeadLetterTopic: "own-dead-letter"}, dl)
	c.sleep = func(context.Context, time.Duration) error {
		t.Error("waited before dead-lettering a permanent error")
		return nil
	}
	calls := 0
	handled := c.deliver(context.Background(), kafka.Message{Topic: "processing", Value: []byte("bad")}, func(context.Context, bus.Message) error {
		calls++
		return fmt.Errorf("handle: %w", bus.Permanent(errors.New("cannot decode")))
	})
	if !handled || calls != 1 {
		t.Errorf("handled = %v after %d calls, want true after 1", handled, calls)
	}
	if len(dl.msgs) != 1 || dl.tops[0] != "own-dead-letter" || dl.msgs[0].Attributes[bus.AttrAttempts] != "1" {
		t.Errorf("dead letters = %+v on %v", dl.msgs, dl.tops)
	}
}
