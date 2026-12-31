//go:build integration

package integration

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/bus/kafka"
	"github.com/no-emr/platform/pkg/bus/postgres"
	busprovider "github.com/no-emr/platform/pkg/bus/provider"
	"github.com/no-emr/platform/pkg/config"
)

// TestBusContract runs the delivery checks against the bus selected by
// NOEMR_TEST_BUS: "postgres" (with NOEMR_TEST_DATABASE_URL) or "kafka" (with
// KAFKA_BROKERS, e.g. localhost:9094). A new
// pkg/bus transport must pass it too. It uses its own topics, so it can run
// next to a dev stack without reaching the platform's services.
//
// Checks: a published message arrives with its key and attributes; a handler
// error redelivers it with an increasing DeliveryAttempt; a message that keeps
// failing, or fails permanently, reaches the dead-letter topic; messages with one key arrive in order.
const (
	testTopic           = "noemr-itest"
	testDeadLetterTopic = "noemr-itest-dead-letter"
)

func TestBusContract(t *testing.T) {
	provider := os.Getenv("NOEMR_TEST_BUS")
	if provider == "" {
		t.Skip("NOEMR_TEST_BUS not set (postgres or kafka)")
	}
	var database config.DatabaseConfig
	if provider == "postgres" {
		setup(t) // applies the migrations
		database = config.DatabaseConfig{DSN: os.Getenv("NOEMR_TEST_DATABASE_URL"), MaxOpenConns: 10, MaxIdleConns: 5}
	}
	run := fmt.Sprintf("%d", time.Now().UnixNano())
	cfg := &config.Config{
		Bus: config.BusConfig{
			Provider:            provider,
			MaxDeliveryAttempts: 5,
			RetryMinBackoff:     10 * time.Millisecond,
			RetryMaxBackoff:     50 * time.Millisecond,
			DeadLetterTopic:     testDeadLetterTopic,
		},
		Database: database,
		Kafka:    config.KafkaConfig{Brokers: []string{envOr("KAFKA_BROKERS", "localhost:9094")}, MaxWait: 100 * time.Millisecond, MaxBytes: 1 << 20, MinBytes: 1},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	consumer := "itest" + run
	if provider == "kafka" {
		if _, err := kafka.EnsureTopics(ctx, cfg.Kafka, []string{testTopic, testDeadLetterTopic}, true, 3, 1); err != nil {
			t.Fatal(err)
		}
	}

	pub, err := busprovider.NewPublisher(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pub.Close()

	var mu sync.Mutex
	attempts := map[string][]int{}
	var order []string
	var gotAttrs map[string]string
	var gotKey string
	handler := func(_ context.Context, m bus.Message) error {
		v := string(m.Value)
		mu.Lock()
		defer mu.Unlock()
		if len(v) < len(run) || v[:len(run)] != run {
			return nil // a message from another run or service
		}
		v = v[len(run):]
		attempts[v] = append(attempts[v], m.DeliveryAttempt)
		switch v {
		case "|plain":
			gotAttrs, gotKey = m.Attributes, string(m.Key)
		case "|flaky":
			if len(attempts[v]) < 3 {
				return fmt.Errorf("transient failure")
			}
		case "|poison":
			return fmt.Errorf("keeps failing")
		case "|permanent":
			return bus.Permanent(fmt.Errorf("permanent failure"))
		default:
			order = append(order, v)
		}
		return nil
	}
	sub, err := busprovider.NewSubscriber(ctx, cfg, testTopic, consumer, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	go func() { _ = sub.Start(ctx, handler) }()

	dead := map[string]bus.Message{}
	dlq, err := busprovider.NewSubscriber(ctx, cfg, testDeadLetterTopic, consumer, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer dlq.Close()
	go func() {
		_ = dlq.Start(ctx, func(_ context.Context, m bus.Message) error {
			if v, ok := strings.CutPrefix(string(m.Value), run); ok {
				mu.Lock()
				dead[v] = m
				mu.Unlock()
			}
			return nil
		})
	}()

	// Let the consumer groups join before publishing
	time.Sleep(2 * time.Second)

	msgs := []bus.Message{
		{Key: []byte("conv-" + run), Value: []byte(run + "|plain"), Attributes: map[string]string{"kind": "test"}},
		{Key: []byte("flaky-" + run), Value: []byte(run + "|flaky")},
		{Key: []byte("poison-" + run), Value: []byte(run + "|poison")},
		{Key: []byte("permanent-" + run), Value: []byte(run + "|permanent")},
	}
	for i := 0; i < 5; i++ {
		msgs = append(msgs, bus.Message{Key: []byte("ordered-" + run), Value: []byte(fmt.Sprintf("%s|ordered-%d", run, i))})
	}
	if err := pub.PublishBatch(ctx, testTopic, msgs); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		done := len(dead) >= 2 && len(attempts["|flaky"]) >= 3 && len(order) >= 5 && gotKey != ""
		mu.Unlock()
		if done {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if gotKey != "conv-"+run || gotAttrs["kind"] != "test" {
		t.Errorf("plain message key %q attrs %v", gotKey, gotAttrs)
	}
	if f := attempts["|flaky"]; len(f) != 3 || f[0] != 1 || f[2] != 3 {
		t.Errorf("flaky attempts = %v, want [1 2 3]", f)
	}
	if p := attempts["|poison"]; len(p) < cfg.Bus.MaxDeliveryAttempts {
		t.Errorf("poison attempts = %v, want %d", p, cfg.Bus.MaxDeliveryAttempts)
	}
	if p := attempts["|permanent"]; len(p) != 1 {
		t.Errorf("permanent failure attempts = %v, want [1]", p)
	}
	for v, want := range map[string]string{"|poison": "5", "|permanent": "1"} {
		m, ok := dead[v]
		if !ok {
			t.Errorf("%s message not dead-lettered (attempts %v)", v, attempts[v])
			continue
		}
		if m.Attributes[bus.AttrSourceTopic] != testTopic || m.Attributes[bus.AttrAttempts] != want {
			t.Errorf("%s dead-letter attributes = %v", v, m.Attributes)
		}
	}
	for i, v := range order {
		if v != fmt.Sprintf("|ordered-%d", i) {
			t.Errorf("order = %v", order)
			break
		}
	}
}

// TestBusTopologySeeded: migration 018 creates every platform subscription,
// so a message published before its consumer first starts is kept
func TestBusTopologySeeded(t *testing.T) {
	e := setup(t)
	have, err := postgres.Subscriptions(context.Background(), e.db, bus.Topology())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range bus.Topology() {
		if !have[r] {
			t.Errorf("no subscription for %s <- %s", r.Topic, r.Consumer)
		}
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
