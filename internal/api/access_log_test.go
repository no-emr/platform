package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/no-emr/platform/internal/access"
)

// ownershipReads are GET routes on a record that read who has access, not the
// record's content: the access service authorizes them itself and they are
// not logged
var ownershipReads = map[string]bool{
	"/v1/patients/:patient_id/grants":     true,
	"/v1/patients/:patient_id/access-log": true,
	"/v1/patients/:patient_id/shares":     true,
	"/v1/patients/:patient_id/inbox":      true,
}

// TestEveryRecordReadIsLogged fails when a GET route on a record does not go
// through an access decision that writes the access log
func TestEveryRecordReadIsLogged(t *testing.T) {
	e := newEnv(t)
	e.server.deps.Records = &fakeRecords{}
	e.server.deps.SignIn = fakeVerifier{}
	h := e.server.Handler()
	fill := strings.NewReplacer(":patient_id", patientID, ":source_id", "33333333-3333-3333-3333-333333333333",
		":fact_id", "33333333-3333-3333-3333-333333333333", ":export_id", "33333333-3333-3333-3333-333333333333")
	checked := 0
	for _, r := range h.(*gin.Engine).Routes() {
		if r.Method != http.MethodGet || !strings.HasPrefix(r.Path, "/v1/patients/:patient_id/") || ownershipReads[r.Path] {
			continue
		}
		checked++
		e.access.calls = nil
		serve(h, r.Method, fill.Replace(r.Path), "only-read")
		if len(e.access.calls) == 0 { // a route for signed-in people only
			serve(h, r.Method, fill.Replace(r.Path), "good.signed.token")
		}
		want := "GET " + openAPIPath(r.Path)
		if len(e.access.calls) != 1 || !access.Logged(e.access.calls[0].action) || e.access.calls[0].resource != want {
			t.Errorf("%s: authorizations %+v, want one logged read of %q", r.Path, e.access.calls, want)
		}
	}
	if checked < 7 {
		t.Errorf("checked %d read routes; the route list changed shape", checked)
	}

	// POST routes that copy the record out read it too
	for _, path := range []string{"/v1/patients/:patient_id/shares", "/v1/patients/:patient_id/exports"} {
		e.access.calls = nil
		serve(h, http.MethodPost, fill.Replace(path), "good.signed.token")
		want := "POST " + openAPIPath(path)
		if len(e.access.calls) != 1 || !access.Logged(e.access.calls[0].action) || e.access.calls[0].resource != want {
			t.Errorf("%s: authorizations %+v, want one logged read of %q", path, e.access.calls, want)
		}
	}

	// A read whose log entry cannot be written is refused, and nothing is returned
	e.access.failLog = true
	w := serve(h, http.MethodGet, "/v1/patients/"+patientID+"/facts", "only-read")
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "f1") {
		t.Errorf("read with a failed log = %d %s", w.Code, w.Body)
	}
}

func TestPeopleRoutes(t *testing.T) {
	e := newEnv(t)
	// Keys cannot use the ownership routes or /v1/me
	for _, path := range []string{"/v1/me", "/v1/patients/" + patientID + "/grants", "/v1/patients/" + patientID + "/access-log"} {
		if w := serve(e.server.Handler(), http.MethodGet, path, "read-key"); w.Code != http.StatusForbidden {
			t.Errorf("%s with a key = %d", path, w.Code)
		}
	}
	// A key without read cannot list its organization's patients
	if w := serve(e.server.Handler(), http.MethodGet, "/v1/patients", "ingest-key"); w.Code != http.StatusForbidden {
		t.Errorf("list with ingest key = %d", w.Code)
	}
	// A signed-in token is refused when sign-in is not configured
	if w := serve(e.server.Handler(), http.MethodGet, "/v1/patients", "a.b.c"); w.Code != http.StatusUnauthorized {
		t.Errorf("token without sign-in = %d", w.Code)
	}
}

type fakeVerifier struct{}

func (fakeVerifier) Verify(_ context.Context, raw string) (*access.Identity, error) {
	if raw != "good.signed.token" {
		return nil, access.ErrInvalidToken
	}
	return &access.Identity{Issuer: "https://issuer.example", Subject: "s1"}, nil
}

func TestSignIn(t *testing.T) {
	e := newEnv(t)
	e.server.deps.SignIn = fakeVerifier{}
	h := e.server.Handler()
	if w := serve(h, http.MethodGet, "/v1/me", "good.signed.token"); w.Code != 200 || !strings.Contains(w.Body.String(), `"principal_id":"p1"`) {
		t.Errorf("me = %d %s", w.Code, w.Body)
	}
	if w := serve(h, http.MethodGet, "/v1/me", "bad.signed.token"); w.Code != http.StatusUnauthorized {
		t.Errorf("bad token = %d", w.Code)
	}
	// Keys still work beside sign-in
	if w := serve(h, http.MethodGet, "/v1/organization", "read-key"); w.Code != 200 {
		t.Errorf("key beside sign-in = %d", w.Code)
	}
	// A person lists records through grants and starts one
	if w := serve(h, http.MethodGet, "/v1/patients", "good.signed.token"); w.Code != 200 || !strings.Contains(w.Body.String(), `"records"`) {
		t.Errorf("records = %d %s", w.Code, w.Body)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/patients", strings.NewReader(`{"role":"custodian","legal_authority":"parent"}`))
	req.Header.Set("Authorization", "Bearer good.signed.token")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"role":"custodian"`) {
		t.Errorf("start record = %d %s", w.Code, w.Body)
	}
	if w := serve(h, http.MethodGet, "/v1/organization", "good.signed.token"); w.Code != http.StatusForbidden {
		t.Errorf("organization for a person = %d", w.Code)
	}
}
