//go:build integration

package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/dispatch"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/outbox"
	"github.com/no-emr/platform/internal/webhook"
	"github.com/no-emr/platform/pkg/bus"
	busprovider "github.com/no-emr/platform/pkg/bus/provider"
	"github.com/no-emr/platform/pkg/config"
)

// TestDispatcherDrain runs the dispatcher as it runs on Cloud Run: nothing
// in the background, one drain per request. A fact write reaches its
// webhook in one drain; a retry waits for a later drain.
func TestDispatcherDrain(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tenantID := createTenant(t, e)

	var mu sync.Mutex
	hits, failFirst := 0, true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		hits++
		if failFirst {
			failFirst = false
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	store := webhook.NewStore(e.db, e.vault, true)
	if _, _, err := store.Create(ctx, tenantID, srv.URL+"/hook", "", nil); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Bus:      config.BusConfig{Provider: "postgres", MaxDeliveryAttempts: 3, RetryMinBackoff: 10 * time.Millisecond, RetryMaxBackoff: 50 * time.Millisecond},
		Database: config.DatabaseConfig{DSN: os.Getenv("NOEMR_TEST_DATABASE_URL"), MaxOpenConns: 5, MaxIdleConns: 2},
	}
	pub, err := busprovider.NewPublisher(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pub.Close()
	sub, err := busprovider.NewSubscriber(ctx, cfg, bus.TopicEvents, "itest-drain-"+uuid.NewString()[:8], 4)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	drainer, ok := sub.(bus.Drainer)
	if !ok {
		t.Fatal("the PostgreSQL subscriber cannot drain")
	}
	parts := dispatch.Parts{
		Relay: outbox.NewRelay(e.db, pub, bus.TopicEvents), Events: drainer, Handle: store.HandleEvent,
		Deliverer: webhook.NewDeliverer(store, config.WebhookConfig{Timeout: 5 * time.Second, MaxAttempts: 3,
			RetryMinBackoff: 300 * time.Millisecond, RetryMaxBackoff: time.Second, Concurrency: 4, AllowPrivate: true}),
	}
	// Other tests' events, if any, go first
	if _, err := dispatch.Drain(ctx, parts); err != nil {
		t.Fatal(err)
	}

	patientID, _, err := e.patients.ResolveByIdentifier(ctx, tenantID, "mrn", "DRAIN-1")
	if err != nil {
		t.Fatal(err)
	}
	writer := ingest.NewWriteService(e.db, e.facts, e.ontology)
	if _, err := writer.RecordFacts(ctx, tenantID, patientID, ingest.Actor{ID: "key:k1", Origin: ingest.OriginAPI},
		ingest.DocAPIEntry, "", "", []clinical.Fact{labFact("eGFR 41")}); err != nil {
		t.Fatal(err)
	}

	got, err := dispatch.Drain(ctx, parts)
	if err != nil {
		t.Fatal(err)
	}
	if got["events_relayed"] < 1 || got["events_handled"] < 1 || got["webhooks_attempted"] != 1 {
		t.Fatalf("first drain = %v", got)
	}
	// The retry is not due yet: a drain now sends nothing and returns
	if got, err := dispatch.Drain(ctx, parts); err != nil || got["webhooks_attempted"] != 0 {
		t.Fatalf("drain before the retry is due = %v %v", got, err)
	}
	time.Sleep(400 * time.Millisecond)
	if got, err := dispatch.Drain(ctx, parts); err != nil || got["webhooks_attempted"] != 1 {
		t.Fatalf("drain after the retry is due = %v %v", got, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if hits != 2 {
		t.Errorf("endpoint hit %d times, want 2", hits)
	}
	if n := count(t, e, `SELECT COUNT(*) FROM webhook_delivery WHERE tenant_id = $1 AND status = 'pending'`, tenantID); n != 0 {
		t.Errorf("%d deliveries still pending", n)
	}
}

// A subscriber's drain ends when nothing is ready, also when a message
// keeps failing
func TestBusDrainEnds(t *testing.T) {
	setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg := &config.Config{
		Bus:      config.BusConfig{Provider: "postgres", MaxDeliveryAttempts: 2, RetryMinBackoff: time.Hour, RetryMaxBackoff: time.Hour, DeadLetterTopic: testDeadLetterTopic},
		Database: config.DatabaseConfig{DSN: os.Getenv("NOEMR_TEST_DATABASE_URL"), MaxOpenConns: 5, MaxIdleConns: 2},
	}
	pub, err := busprovider.NewPublisher(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pub.Close()
	sub, err := busprovider.NewSubscriber(ctx, cfg, testTopic, "itest-busdrain-"+uuid.NewString()[:8], 2)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	for _, v := range []string{"a", "b", "c", "fail"} {
		if err := pub.Publish(ctx, testTopic, []byte(v), []byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	seen := map[string]int{}
	handler := func(_ context.Context, m bus.Message) error {
		mu.Lock()
		defer mu.Unlock()
		seen[string(m.Value)]++
		if string(m.Value) == "fail" {
			return context.DeadlineExceeded
		}
		return nil
	}
	n, err := sub.(bus.Drainer).Drain(ctx, handler)
	if err != nil || n != 4 || seen["a"] != 1 || seen["fail"] != 1 {
		t.Fatalf("drain = %d %v, seen %v", n, err, seen)
	}
	if n, err := sub.(bus.Drainer).Drain(ctx, handler); err != nil || n != 0 {
		t.Fatalf("second drain = %d %v (the failed message waits for its backoff)", n, err)
	}
}
