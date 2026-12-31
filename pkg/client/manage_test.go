package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestManageRoutes(t *testing.T) {
	var gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotPath, gotBody = r.Method+" "+r.URL.RequestURI(), string(b)
		switch r.URL.Path {
		case "/v1/patients":
			_, _ = w.Write([]byte(`{"patients":[{"patient_id":"p1"}],"total_count":1}`))
		case "/v1/patients/p1/documents":
			_, _ = w.Write([]byte(`{"documents":[{"source_id":"s1","has_original":true}],"total_count":1}`))
		case "/v1/patients/p1/documents/s1/content":
			_, _ = w.Write([]byte("original bytes"))
		case "/v1/patients/p1/facts/f1/corrections":
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"fact_id":"f2","superseded_fact_id":"f1","source_id":"s2"}`))
		case "/v1/patients/p1/links":
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"link_id":"l1"}`))
		case "/v1/patients/p1/links/l1/retraction":
			w.WriteHeader(201)
		case "/v1/tags":
			_, _ = w.Write([]byte(`{"tags":[{"tag_id":"ORGAN_RENAL"}],"total_count":1}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, nil)
	ctx := context.Background()

	if l, err := c.ListPatients(ctx, "k", 10, 0); err != nil || l.Patients[0].PatientID != "p1" || gotPath != "GET /v1/patients?limit=10" {
		t.Errorf("patients = %+v %v %s", l, err, gotPath)
	}
	if d, err := c.ListDocuments(ctx, "k", "p1", 0, 0); err != nil || !d.Documents[0].HasOriginal {
		t.Errorf("documents = %+v %v", d, err)
	}
	if b, err := c.DownloadDocument(ctx, "k", "p1", "s1"); err != nil || string(b) != "original bytes" {
		t.Errorf("download = %q %v", b, err)
	}
	if r, err := c.CorrectFact(ctx, "k", "p1", "f1", Correction{Reason: "typo", RawName: "x"}); err != nil || r.FactID != "f2" ||
		gotBody != `{"reason":"typo","raw_name":"x"}` {
		t.Errorf("correct = %+v %v %s", r, err, gotBody)
	}
	if id, err := c.LinkFacts(ctx, "k", "p1", LinkRequest{SourceFactID: "a", TargetFactID: "b", LinkType: "indicated_for"}); err != nil || id != "l1" {
		t.Errorf("link = %s %v", id, err)
	}
	if err := c.RetractLink(ctx, "k", "p1", "l1", "wrong"); err != nil || gotBody != `{"reason":"wrong"}` {
		t.Errorf("retract = %v %s", err, gotBody)
	}
	if tags, err := c.ListTags(ctx, "k", TagQuery{Search: "renal"}); err != nil || tags.Tags[0].TagID != "ORGAN_RENAL" || gotPath != "GET /v1/tags?search=renal" {
		t.Errorf("tags = %+v %v %s", tags, err, gotPath)
	}
}
