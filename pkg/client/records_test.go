package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRecords(t *testing.T) {
	var query, idem string
	var written struct {
		Facts []NewFact `json:"facts"`
		Label string    `json:"label"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query, idem = r.URL.RawQuery, r.Header.Get("Idempotency-Key")
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/patients/p1/facts":
			if err := json.NewDecoder(r.Body).Decode(&written); err != nil {
				t.Error(err)
			}
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"source_id":"s1","fact_ids":["f1"],"by_local_id":{"a":"f1"},"links_stored":0}`))
		case "POST /v1/patients/p2/facts":
			w.WriteHeader(422)
			_, _ = w.Write([]byte(`{"error":{"code":"INVALID_FACTS","message":"m","details":{"unknown_tags":["LAB_X"]}}}`))
		case "GET /v1/patients/p1/facts":
			_, _ = w.Write([]byte(`{"facts":[{"fact_id":"f1","ts":"2026-09-01T00:00:00Z","quantity":{"value":41,"unit":"mL/min"}}],"links":[{"link_id":"l1"}],"total_count":3,"has_more":true}`))
		case "GET /v1/patients/p1/facts/f1/related":
			_, _ = w.Write([]byte(`{"root_fact_id":"f1","facts":[],"links":[]}`))
		case "GET /v1/patients/p1/timeline":
			_, _ = w.Write([]byte(`{"timeline":[{"date":"2026-09","events":[{"fact_id":"f1","ts":"2026-09-01T00:00:00Z"}]}],"total_count":1}`))
		case "GET /v1/patients/p1/summary":
			_, _ = w.Write([]byte(`{"patient_id":"p1","summary_generated_at":"2026-09-01T00:00:00Z","sections":{"allergies":[{"fact_id":"f2","ts":"2026-09-01T00:00:00Z"}]},"allergy_status":"recorded","needs_review":[]}`))
		default:
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(429)
			_, _ = w.Write([]byte(`{"error":{"code":"RATE_LIMITED","message":"m"}}`))
		}
	}))
	defer srv.Close()
	c := New(srv.URL, nil)
	ctx := context.Background()

	rec, err := c.RecordFacts(ctx, "k", "p1", FactWrite{IdempotencyKey: "i1", Label: "feed",
		Facts: []NewFact{{ID: "a", FactType: "FACT_LAB", RawName: "eGFR 41", Tags: []string{"FACT_LAB"}, Confidence: 1}}})
	if err != nil || rec.ByLocalID["a"] != "f1" || idem != "i1" || written.Label != "feed" || written.Facts[0].RawName != "eGFR 41" {
		t.Errorf("record = %+v %v", rec, err)
	}
	_, err = c.RecordFacts(ctx, "k", "p2", FactWrite{})
	if apiErr, ok := err.(*APIError); !ok || apiErr.Details["unknown_tags"] == nil || !IsClientError(err) {
		t.Errorf("invalid write error = %#v", err)
	}

	page, err := c.GetFacts(ctx, "k", "p1", FactQuery{FactTypes: []string{"FACT_LAB", "FACT_VITAL"}, ExcludeHistorical: true, IncludeLinks: true, Limit: 1})
	if err != nil || !page.HasMore || *page.Facts[0].Quantity.Value != 41 || page.Links[0].LinkID != "l1" ||
		query != "fact_types=FACT_LAB%2CFACT_VITAL&include_historical=false&include_links=true&limit=1" {
		t.Errorf("facts = %+v %v query %q", page, err, query)
	}
	if g, err := c.RelatedFacts(ctx, "k", "p1", "f1", RelatedQuery{Depth: 2}); err != nil || g.RootFactID != "f1" || query != "depth=2" {
		t.Errorf("related = %+v %v", g, err)
	}
	if tl, err := c.Timeline(ctx, "k", "p1", TimelineQuery{GroupBy: "month"}); err != nil || tl.Buckets[0].Events[0].FactID != "f1" {
		t.Errorf("timeline = %+v %v", tl, err)
	}
	if s, err := c.PatientSummary(ctx, "k", "p1", "allergies"); err != nil || s.AllergyStatus != "recorded" || len(s.Sections["allergies"]) != 1 {
		t.Errorf("summary = %+v %v", s, err)
	}

	_, err = c.Organization(ctx, "k")
	if wait, limited := IsRateLimited(err); !limited || wait != 30*time.Second || IsClientError(err) {
		t.Errorf("429: limited=%v wait=%v clientError=%v", limited, wait, IsClientError(err))
	}
}
