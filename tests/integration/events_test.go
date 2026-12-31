//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/api"
	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/mcp"
	"github.com/no-emr/platform/internal/outbox"
	"github.com/no-emr/platform/internal/tenant"
	"github.com/no-emr/platform/internal/webhook"
	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/client"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/events"
	"github.com/no-emr/platform/pkg/models"
	"github.com/no-emr/platform/pkg/storage"
	"github.com/no-emr/platform/pkg/vault"
)

// batchProducer keeps published batches, or refuses them
type batchProducer struct {
	capturingProducer
	err  error
	msgs []bus.Message
}

func (p *batchProducer) PublishBatch(_ context.Context, _ string, m []bus.Message) error {
	if p.err != nil {
		return p.err
	}
	p.msgs = append(p.msgs, m...)
	return nil
}

// eventsOf returns the published events of one tenant; other tests share the outbox
func (p *batchProducer) eventsOf(tenantID string) []bus.Message {
	var out []bus.Message
	for _, m := range p.msgs {
		if e, err := events.Decode(m.Value); err == nil && e.TenantID == tenantID {
			out = append(out, m)
		}
	}
	return out
}

func drain(t *testing.T, relay *outbox.Relay) {
	t.Helper()
	for {
		n, err := relay.RelayOnce(context.Background())
		if err != nil {
			t.Fatalf("relay: %v", err)
		}
		if n == 0 {
			return
		}
	}
}

func count(t *testing.T, e *env, query string, args ...interface{}) int {
	t.Helper()
	var n int
	if err := e.db.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func labFact(raw string) clinical.Fact {
	return clinical.Fact{FactType: "FACT_LAB", RawName: raw, Tags: []string{"FACT_LAB", "LAB_RENAL_FUNCTION"}, Confidence: 1,
		Data: map[string]interface{}{"test_name": "eGFR", "value": 41.0, "unit": "mL/min/1.73m2"}}
}

func TestFactWriteEvents(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tenantID := createTenant(t, e)
	patientID, _, err := e.patients.ResolveByIdentifier(ctx, tenantID, "mrn", "EV-1")
	if err != nil {
		t.Fatal(err)
	}
	writer := ingest.NewWriteService(e.db, e.facts, e.ontology)
	actor := ingest.Actor{ID: "key:k1", Origin: ingest.OriginAPI}

	lab := labFact("eGFR 41")
	lab.ID = "lab"
	cond := clinical.Fact{ID: "ckd", FactType: "FACT_CONDITION", RawName: "CKD stage 3", Assertion: "present", Status: "active",
		Tags: []string{"FACT_CONDITION", "COND_CKD_STAGE3"}, Confidence: 1}
	res, err := writer.RecordFacts(ctx, tenantID, patientID, actor, ingest.DocAPIEntry, "", "ev-key", []clinical.Fact{lab, cond})
	if err != nil {
		t.Fatal(err)
	}
	// Neither a replay nor a refused write is a change
	if again, err := writer.RecordFacts(ctx, tenantID, patientID, actor, ingest.DocAPIEntry, "", "ev-key", []clinical.Fact{lab, cond}); err != nil || !again.Replayed {
		t.Fatalf("replay = %+v %v", again, err)
	}
	bad := labFact("x")
	bad.Tags = []string{"LAB_NOT_REAL"}
	if _, err := writer.RecordFacts(ctx, tenantID, patientID, actor, ingest.DocAPIEntry, "", "", []clinical.Fact{bad}); err == nil {
		t.Fatal("invalid write accepted")
	}
	corrected, err := writer.CorrectFact(ctx, tenantID, patientID, actor, res.ByLocalID["lab"], labFact("eGFR 43"), "typo")
	if err != nil {
		t.Fatal(err)
	}
	linkID, err := writer.LinkFacts(ctx, tenantID, patientID, actor, res.ByLocalID["ckd"], corrected.FactIDs[0], "manifested_by", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.RetractLink(ctx, tenantID, patientID, actor, linkID, "wrong"); err != nil {
		t.Fatal(err)
	}

	// A failed publish loses nothing
	pub := &batchProducer{err: errors.New("bus down")}
	relay := outbox.NewRelay(e.db, pub, bus.TopicEvents)
	if _, err := relay.RelayOnce(ctx); err == nil {
		t.Error("relay hid a publish failure")
	}
	if n := count(t, e, `SELECT COUNT(*) FROM event_outbox WHERE tenant_id = $1`, tenantID); n != 4 {
		t.Fatalf("outbox = %d events, want 4", n)
	}
	pub.err = nil
	drain(t, relay)
	if n := count(t, e, `SELECT COUNT(*) FROM event_outbox WHERE tenant_id = $1`, tenantID); n != 0 {
		t.Errorf("%d events left in the outbox", n)
	}

	got := pub.eventsOf(tenantID)
	want := []string{events.TypeFactsRecorded, events.TypeFactCorrected, events.TypeLinkAdded, events.TypeLinkRetracted}
	if len(got) != len(want) {
		t.Fatalf("published %d events, want %d", len(got), len(want))
	}
	for i, m := range got {
		env, _ := events.Decode(m.Value)
		if env.Type != want[i] || env.EventID == "" || string(m.Key) != patientID {
			t.Errorf("event %d = %+v key %s, want %s", i, env, m.Key, want[i])
		}
	}
	var recorded events.FactsRecorded
	json.Unmarshal(got[0].Value, &recorded)
	if recorded.SourceID != res.SourceID || len(recorded.FactIDs) != 2 || recorded.RecordedBy != "key:k1" || recorded.Origin != "api" {
		t.Errorf("facts.recorded = %+v", recorded)
	}
	var correction events.FactCorrected
	json.Unmarshal(got[1].Value, &correction)
	if correction.FactID != corrected.FactIDs[0] || correction.SupersededFactID != res.ByLocalID["lab"] {
		t.Errorf("fact.corrected = %+v", correction)
	}
	var retracted events.LinkChanged
	json.Unmarshal(got[3].Value, &retracted)
	if retracted.LinkID != linkID || retracted.LinkType != "manifested_by" {
		t.Errorf("link.retracted = %+v", retracted)
	}
}

func TestWebhookDelivery(t *testing.T) {
	e := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tenantID, other := createTenant(t, e), createTenant(t, e)

	type hit struct {
		path, signature string
		body            []byte
	}
	var mu sync.Mutex
	var hits []hit
	failures := 2 // /flaky answers 500 this many times
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		hits = append(hits, hit{r.URL.Path, r.Header.Get(events.HeaderSignature), body})
		if r.URL.Path == "/dead" || (r.URL.Path == "/flaky" && failures > 0) {
			failures--
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()

	strict := webhook.NewStore(e.db, e.vault, false)
	var verr *webhook.ValidationError
	if _, _, err := strict.Create(ctx, tenantID, srv.URL, "", nil); !errors.As(err, &verr) {
		t.Errorf("http URL accepted outside development: %v", err)
	}
	store := webhook.NewStore(e.db, e.vault, true)
	if _, _, err := store.Create(ctx, uuid.NewString(), srv.URL, "", nil); !errors.Is(err, webhook.ErrNotFound) {
		t.Errorf("unknown tenant: %v", err)
	}
	flaky, secret, err := store.Create(ctx, tenantID, srv.URL+"/flaky", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Create(ctx, tenantID, srv.URL+"/dead", "", []string{events.TypeFactsRecorded}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Create(ctx, tenantID, srv.URL+"/corrections", "", []string{events.TypeFactCorrected}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Create(ctx, other, srv.URL+"/other", "", nil); err != nil {
		t.Fatal(err)
	}

	payload, _ := json.Marshal(&events.FactsRecorded{Envelope: events.Envelope{Type: events.TypeFactsRecorded, EventID: uuid.NewString(), TenantID: tenantID},
		Change: events.Change{PatientID: "p1"}})
	for i := 0; i < 2; i++ { // the bus delivers twice
		if err := store.HandleEvent(ctx, bus.Message{Value: payload}); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, e, `SELECT COUNT(*) FROM webhook_delivery WHERE tenant_id = $1`, tenantID); n != 2 {
		t.Fatalf("stored %d deliveries, want 2 (flaky and dead, once each)", n)
	}
	if n := count(t, e, `SELECT COUNT(*) FROM webhook_delivery WHERE tenant_id = $1 AND position('p1'::bytea IN payload_enc) > 0`, tenantID); n != 0 {
		t.Error("delivery payload stored in plaintext")
	}

	// Two dispatchers share the work
	done := make(chan error, 2)
	for i := 0; i < 2; i++ {
		d := webhook.NewDeliverer(store, config.WebhookConfig{Timeout: time.Second, MaxAttempts: 3, RetryMinBackoff: 50 * time.Millisecond,
			RetryMaxBackoff: 100 * time.Millisecond, Concurrency: 4, AllowPrivate: true})
		go func() { done <- d.Run(ctx) }()
	}
	deadline := time.Now().Add(15 * time.Second)
	for count(t, e, `SELECT COUNT(*) FROM webhook_delivery WHERE tenant_id = $1 AND status = 'pending'`, tenantID) > 0 {
		if time.Now().After(deadline) {
			t.Fatal("deliveries still pending")
		}
		time.Sleep(100 * time.Millisecond)
	}
	cancel()
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}

	byPath := map[string]int{}
	for _, h := range hits {
		byPath[h.path]++
		if h.path == "/flaky" {
			if err := events.VerifySignature(secret, h.signature, h.body, time.Now(), 0); err != nil || string(h.body) != string(payload) {
				t.Errorf("delivery not verifiable: %v", err)
			}
		}
	}
	if byPath["/dead"] != 3 || byPath["/flaky"] < 1 || byPath["/flaky"] > 3 || byPath["/corrections"] != 0 || byPath["/other"] != 0 {
		t.Errorf("requests = %v", byPath)
	}
	if n := count(t, e, `SELECT COUNT(*) FROM webhook_delivery WHERE tenant_id = $1 AND payload_enc IS NOT NULL`, tenantID); n != 0 {
		t.Error("finished deliveries keep their payload")
	}

	ctx = context.Background()
	hooks, err := store.List(ctx, tenantID)
	if err != nil || len(hooks) != 3 || hooks[0].LastDeliveredAt == nil || hooks[0].Failed != 0 || hooks[1].Failed != 1 || hooks[1].LastError != "http_500" {
		t.Errorf("webhooks = %+v %v", hooks, err)
	}
	if err := store.Delete(ctx, other, flaky.ID); !errors.Is(err, webhook.ErrNotFound) {
		t.Errorf("another tenant deleted the webhook: %v", err)
	}
	if err := store.Delete(ctx, tenantID, flaky.ID); err != nil {
		t.Error(err)
	}
}

func TestRateLimits(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tenantID := createTenant(t, e)
	set := func(hour, day int) {
		if _, err := e.db.Exec(ctx, `UPDATE tenants SET rate_limit_per_hour = $2, rate_limit_per_day = $3 WHERE id = $1`, tenantID, hour, day); err != nil {
			t.Fatal(err)
		}
	}
	limiter := tenant.NewLimiter(e.db)

	set(20, 0)
	var wg sync.WaitGroup
	var mu sync.Mutex
	allowed, refused := 0, 0
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := limiter.Allow(ctx, tenantID)
			var limit *tenant.LimitError
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				allowed++
			case errors.As(err, &limit) && limit.Period == "hour" && limit.RetryAfter <= time.Hour:
				refused++
			default:
				t.Errorf("allow: %v", err)
			}
		}()
	}
	wg.Wait()
	if allowed != 20 || refused != 10 {
		t.Errorf("concurrent requests: %d allowed, %d refused; want 20 and 10", allowed, refused)
	}

	// The next hour starts over; the day's count goes on
	if _, err := e.db.Exec(ctx, `UPDATE tenant_usage SET hour_start = hour_start - INTERVAL '1 hour' WHERE tenant_id = $1`, tenantID); err != nil {
		t.Fatal(err)
	}
	set(20, 21)
	if err := limiter.Allow(ctx, tenantID); err != nil {
		t.Errorf("new hour: %v", err)
	}
	var limit *tenant.LimitError
	if err := limiter.Allow(ctx, tenantID); !errors.As(err, &limit) || limit.Period != "day" {
		t.Errorf("day limit: %v", err)
	}
	set(0, 0)
	if err := limiter.Allow(ctx, tenantID); err != nil {
		t.Errorf("unlimited: %v", err)
	}

	if err := limiter.Allow(ctx, uuid.NewString()); !errors.Is(err, tenant.ErrNotFound) {
		t.Errorf("unknown tenant: %v", err)
	}
}

// TestClientRoundTripAndTenantDeletion drives the real API with pkg/client,
// then deletes the organization and checks nothing of it is left
func TestClientRoundTripAndTenantDeletion(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	patients := clinical.NewPatientResolver(e.db).WithSealer(e.vault)
	store, err := storage.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	artifacts := vault.NewArtifactStore(store, e.vault)
	tenants := tenant.NewStore(e.db)
	svc := tenant.NewService(tenants).WithKeys(e.vault).WithArtifacts(artifacts)
	hooks := webhook.NewStore(e.db, e.vault, true)
	server := httptest.NewServer(api.NewServer(api.Deps{Tenants: svc, Access: access.NewService(e.db, svc), Keys: tenants, Patients: patients, Sources: e.sources, Facts: e.facts,
		Records: mcp.NewTools(e.facts, patients, e.ontology), Writer: ingest.NewWriteService(e.db, e.facts, e.ontology).WithSealer(e.vault),
		Webhooks: hooks, Limiter: tenant.NewLimiter(e.db), Artifacts: artifacts, Producer: &capturingProducer{}}).Handler())
	defer server.Close()

	onboard := func(name string) *tenant.Onboarded {
		o, err := svc.Onboard(ctx, &models.Tenant{Name: name, OrgType: models.OrgClinic, RateLimitPerHour: 100, RateLimitPerDay: 1000}, "k", []string{"ingest", "read"})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	gone, kept := onboard("Closing Clinic"), onboard("Staying Clinic")
	c := client.New(server.URL, nil)

	fill := func(key string) (string, *client.FactsRecorded) {
		p, err := c.ResolvePatient(ctx, key, client.Identifier{Kind: "mrn", Value: "DEL-1"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.UploadDocument(ctx, key, p.PatientID, client.Upload{Data: []byte("%PDF-1.4 x"), MimeType: "application/pdf"}); err != nil {
			t.Fatal(err)
		}
		rec, err := c.RecordFacts(ctx, key, p.PatientID, client.FactWrite{Facts: []client.NewFact{
			{ID: "lab", FactType: "FACT_LAB", RawName: "eGFR 41", Tags: []string{"FACT_LAB", "LAB_RENAL_FUNCTION"}, Confidence: 1,
				Data: map[string]interface{}{"test_name": "eGFR", "value": 41, "unit": "mL/min/1.73m2", "collection_date": time.Now().Format("2006-01-02")}},
			{ID: "ckd", FactType: "FACT_CONDITION", RawName: "CKD stage 3", Assertion: "present", Status: "active",
				Tags: []string{"FACT_CONDITION", "COND_CKD_STAGE3"}, Confidence: 1, Links: []client.NewLink{{Target: "lab", Relationship: "manifested_by"}}},
		}})
		if err != nil {
			t.Fatal(err)
		}
		return p.PatientID, rec
	}
	patientID, rec := fill(gone.APIKey)
	keptPatient, _ := fill(kept.APIKey)

	page, err := c.GetFacts(ctx, gone.APIKey, patientID, client.FactQuery{FactTypes: []string{"FACT_LAB"}, IncludeLinks: true})
	if err != nil || page.TotalCount != 1 || page.Facts[0].FactID != rec.ByLocalID["lab"] || page.Facts[0].Quantity == nil || len(page.Links) != 1 {
		t.Errorf("facts = %+v %v", page, err)
	}
	if g, err := c.RelatedFacts(ctx, gone.APIKey, patientID, rec.ByLocalID["ckd"], client.RelatedQuery{}); err != nil || len(g.Facts) != 2 {
		t.Errorf("related = %+v %v", g, err)
	}
	if tl, err := c.Timeline(ctx, gone.APIKey, patientID, client.TimelineQuery{GroupBy: "year"}); err != nil || tl.TotalCount != 2 {
		t.Errorf("timeline = %+v %v", tl, err)
	}
	if s, err := c.PatientSummary(ctx, gone.APIKey, patientID); err != nil || len(s.Sections["conditions"]) != 1 || s.AllergyStatus != "not_recorded" {
		t.Errorf("summary = %+v %v", s, err)
	}
	var apiErr *client.APIError
	if _, err := c.PatientSummary(ctx, kept.APIKey, patientID); !errors.As(err, &apiErr) || apiErr.Status != 404 {
		t.Errorf("another organization read the record: %v", err)
	}

	// A correction, a pending webhook delivery and a legacy artifact must not get in the way
	writer := ingest.NewWriteService(e.db, e.facts, e.ontology)
	actor := ingest.Actor{ID: "key:k", Origin: ingest.OriginAPI}
	if _, err := writer.CorrectFact(ctx, gone.Tenant.ID, patientID, actor, rec.ByLocalID["lab"], labFact("eGFR 43"), "typo"); err != nil {
		t.Fatal(err)
	}
	if err := writer.RetractLink(ctx, gone.Tenant.ID, patientID, actor, page.Links[0].LinkID, "wrong"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := hooks.Create(ctx, gone.Tenant.ID, server.URL, "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := hooks.Enqueue(ctx, &events.Envelope{Type: events.TypeFactsRecorded, EventID: "e1", TenantID: gone.Tenant.ID}, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	legacy := uuid.NewString()
	uri, err := store.Put(ctx, legacy, []byte("plaintext"), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.sources.CreateSource(ctx, ingest.NewSource(legacy, gone.Tenant.ID, "api", legacy, "text/plain", uri, []byte("plaintext"))); err != nil {
		t.Fatal(err)
	}
	artifact := count(t, e, `SELECT COUNT(*) FROM source_document WHERE tenant_id = $1 AND storage_uri LIKE '%tenants/%'`, gone.Tenant.ID)
	if artifact != 1 {
		t.Fatalf("stored artifacts = %d", artifact)
	}

	if err := svc.Delete(ctx, gone.Tenant.ID); !errors.Is(err, tenant.ErrActive) {
		t.Fatalf("active tenant deleted: %v", err)
	}
	gone.Tenant.Status = models.TenantStatusSuspended
	if _, err := svc.Update(ctx, gone.Tenant); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, gone.Tenant.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}

	rows, err := e.db.Query(ctx, `SELECT c.table_name FROM information_schema.columns c JOIN information_schema.tables t USING (table_schema, table_name)
		WHERE c.table_schema = 'public' AND c.column_name = 'tenant_id' AND t.table_type = 'BASE TABLE'`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		rows.Scan(&name)
		tables = append(tables, name)
	}
	rows.Close()
	if len(tables) < 10 {
		t.Fatalf("tenant tables = %v", tables)
	}
	for _, name := range tables {
		if n := count(t, e, `SELECT COUNT(*) FROM `+name+` WHERE tenant_id::text = $1`, gone.Tenant.ID); n != 0 {
			t.Errorf("%s keeps %d rows of the deleted tenant", name, n)
		}
	}
	if _, err := store.Get(ctx, legacy); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("legacy artifact survived: %v", err)
	}
	if _, err := c.Organization(ctx, gone.APIKey); !client.IsClientError(err) {
		t.Errorf("key of a deleted tenant: %v", err)
	}
	if err := svc.Delete(ctx, gone.Tenant.ID); !errors.Is(err, tenant.ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
	// A late job of the deleted tenant is recognisable as such
	if err := e.sources.RecordFailure(ctx, ingest.ExtractionLog{TenantID: gone.Tenant.ID, SourceID: legacy, StartedAt: time.Now()}); !errors.Is(err, ingest.ErrNotFound) {
		t.Errorf("failure for a deleted source: %v", err)
	}
	// The other organization is untouched
	if s, err := c.PatientSummary(ctx, kept.APIKey, keptPatient); err != nil || len(s.Sections["conditions"]) != 1 {
		t.Errorf("other organization after deletion = %+v %v", s, err)
	}
}

// TestKeyRotationDuringSeal: dropping cached keys must not zero a key another
// goroutine is encrypting with
func TestKeyRotationDuringSeal(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tenantID := createTenant(t, e)
	stop := make(chan struct{})
	go func() {
		defer close(stop)
		for i := 0; i < 200; i++ {
			e.vault.Forget(tenantID)
		}
	}()
	for sealing := true; sealing; {
		select {
		case <-stop:
			sealing = false
		default:
		}
		sealed, err := e.vault.Seal(ctx, tenantID, "test", "r", []byte("value"))
		if err != nil {
			t.Fatal(err)
		}
		e.vault.Forget(tenantID)
		if got, err := e.vault.Open(ctx, tenantID, "test", "r", sealed); err != nil || string(got) != "value" {
			t.Fatalf("open = %q %v", got, err)
		}
	}
}
