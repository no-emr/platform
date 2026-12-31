package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClient(t *testing.T) {
	var lastQuery, lastIdem, lastCT string
	var lastBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer nmr_k" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":{"code":"UNAUTHENTICATED","message":"invalid API key"}}`))
			return
		}
		lastQuery, lastIdem, lastCT = r.URL.RawQuery, r.Header.Get("Idempotency-Key"), r.Header.Get("Content-Type")
		lastBody, _ = io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/v1/organization":
			_, _ = w.Write([]byte(`{"tenant_id":"t1","org_type":"clinic","scopes":["ingest"]}`))
		case "/v1/patients":
			if string(lastBody) == `{"identifiers":[{"kind":"phone","value":"+2"}]}` {
				w.WriteHeader(409)
				_, _ = w.Write([]byte(`{"error":{"code":"PATIENT_LIMIT","message":"x"}}`))
				return
			}
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"patient_id":"p1","created":true}`))
		case "/v1/patients/p1/documents":
			w.WriteHeader(202)
			_, _ = w.Write([]byte(`{"source_id":"s1","status":"pending"}`))
		case "/v1/patients/p1/documents/s1":
			_, _ = w.Write([]byte(`{"source_id":"s1","status":"completed","client_ref":"r","facts_total":2}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := New(srv.URL+"/", nil)
	ctx := context.Background()

	org, err := c.Organization(ctx, "nmr_k")
	if err != nil || org.TenantID != "t1" || org.Scopes[0] != "ingest" {
		t.Errorf("organization = %+v %v", org, err)
	}
	if _, err := c.Organization(ctx, "bad"); !IsClientError(err) {
		t.Errorf("bad key error = %v", err)
	}
	p, err := c.ResolvePatient(ctx, "nmr_k", Identifier{Kind: "phone", Value: "+1"})
	if err != nil || p.PatientID != "p1" || !p.Created {
		t.Errorf("patient = %+v %v", p, err)
	}
	if _, err := c.ResolvePatient(ctx, "nmr_k", Identifier{Kind: "phone", Value: "+2"}); err != ErrPatientLimit {
		t.Errorf("limit error = %v", err)
	}
	up, err := c.UploadDocument(ctx, "nmr_k", "p1", Upload{Data: []byte("png"), MimeType: "image/png", ClientRef: "conv:1:2",
		Note: "new rx", IdempotencyKey: "k1"})
	if err != nil || up.SourceID != "s1" || lastIdem != "k1" || lastCT != "image/png" || string(lastBody) != "png" ||
		lastQuery != "client_ref=conv%3A1%3A2&note=new+rx" {
		t.Errorf("upload = %+v %v query=%q", up, err, lastQuery)
	}
	doc, err := c.GetDocument(ctx, "nmr_k", "p1", "s1")
	if err != nil || doc.ClientRef != "r" || doc.FactsTotal != 2 {
		t.Errorf("document = %+v %v", doc, err)
	}
	if _, err := c.GetDocument(ctx, "nmr_k", "p1", "nope"); !IsClientError(err) {
		t.Errorf("missing document error = %v", err)
	}
}
