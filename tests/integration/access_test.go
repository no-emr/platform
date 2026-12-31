//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/api"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/tenant"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/models"
	"github.com/no-emr/platform/pkg/storage"
	"github.com/no-emr/platform/pkg/vault"
)

const testIssuer = "https://issuer.test"

// signer issues sign-in tokens from a local test issuer
type signer struct {
	t   *testing.T
	sig jose.Signer
}

func newSigner(t *testing.T) (*signer, *access.Verifier) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	verifier := access.NewStaticVerifier(access.Issuer{URL: testIssuer, Audience: "noemr-test"},
		&oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}})
	return &signer{t, sig}, verifier
}

func (s *signer) token(subject, audience string, ttl time.Duration) string {
	s.t.Helper()
	now := time.Now()
	raw, err := jwt.Signed(s.sig).Claims(jwt.Claims{Issuer: testIssuer, Subject: subject, Audience: jwt.Audience{audience},
		IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(ttl))}).Serialize()
	if err != nil {
		s.t.Fatal(err)
	}
	return raw
}

func TestPeopleGrantsAndClaiming(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	gin.SetMode(gin.TestMode)
	tenants := tenant.NewStore(e.db)
	fs, _ := storage.NewFileStore(t.TempDir())
	artifacts := vault.NewArtifactStore(fs, e.vault)
	svc := tenant.NewService(tenants).WithKeys(e.vault).WithArtifacts(artifacts)
	accessSvc := access.NewService(e.db, svc)
	issuer, verifier := newSigner(t)
	server := api.NewServer(api.Deps{Tenants: svc, Keys: tenants, Access: accessSvc, SignIn: verifier,
		Patients: e.patients, Sources: e.sources, Facts: e.facts, Records: e.tools,
		Writer: ingest.NewWriteService(e.db, e.facts, e.ontology), Artifacts: artifacts, Producer: &capturingProducer{}, MaxUploadBytes: 1 << 20})

	do := func(token, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewReader([]byte(body)))
		req.Header.Set("Authorization", "Bearer "+token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		server.Handler().ServeHTTP(w, req)
		return w
	}
	field := func(w *httptest.ResponseRecorder, name string) string {
		t.Helper()
		var m map[string]interface{}
		json.Unmarshal(w.Body.Bytes(), &m)
		v, _ := m[name].(string)
		return v
	}
	alice, bob := issuer.token("alice", "noemr-test", time.Hour), issuer.token("bob", "noemr-test", time.Hour)

	// Sign-in checks audience and expiry; nothing of the token is stored
	if w := do(issuer.token("alice", "another-app", time.Hour), "GET", "/v1/me", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("wrong audience = %d", w.Code)
	}
	if w := do(issuer.token("alice", "noemr-test", -time.Minute), "GET", "/v1/me", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("expired token = %d", w.Code)
	}
	bobID := field(do(bob, "GET", "/v1/me", ""), "principal_id")
	if bobID == "" || field(do(bob, "GET", "/v1/me", ""), "principal_id") != bobID {
		t.Fatalf("principal is not stable")
	}

	// Alice starts her own record; one person owns one record
	w := do(alice, "POST", "/v1/patients", `{"role":"owner","date_of_birth":"1970-02-03"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("start record = %d %s", w.Code, w.Body)
	}
	record := field(w, "patient_id")
	base := "/v1/patients/" + record
	if w := do(alice, "POST", "/v1/patients", `{"role":"owner"}`); w.Code != http.StatusConflict {
		t.Errorf("second owned record = %d", w.Code)
	}
	var orgType string
	e.db.QueryRow(ctx, `SELECT t.org_type FROM tenants t JOIN access_grant g ON g.tenant_id = t.id WHERE g.patient_id = $1`, record).Scan(&orgType)
	if orgType != string(models.OrgIndividual) {
		t.Errorf("record org_type = %q", orgType)
	}

	// The owner writes and reads; the write is recorded as hers
	if w := do(alice, "POST", base+"/facts", `{"facts":[{"fact_type":"FACT_CONDITION","raw_name":"Asthma","assertion":"present","tags":["FACT_CONDITION"],"confidence":0.9}]}`); w.Code != http.StatusCreated {
		t.Fatalf("owner write = %d %s", w.Code, w.Body)
	}
	if w := do(alice, "GET", base+"/facts", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "Asthma") {
		t.Fatalf("owner read = %d %s", w.Code, w.Body)
	}

	// Bob has no grant: the record is not found, exactly like one that does not exist
	none := do(bob, "GET", base+"/facts", "")
	missing := do(bob, "GET", "/v1/patients/00000000-0000-0000-0000-000000000001/facts", "")
	if none.Code != http.StatusNotFound || none.Body.String() != missing.Body.String() {
		t.Errorf("no grant = %d %s; missing = %s", none.Code, none.Body, missing.Body)
	}

	// Grant rules
	for body, want := range map[string]int{
		`{"principal_id":"` + bobID + `","role":"owner"}`:                         422,
		`{"principal_id":"` + bobID + `","role":"app"}`:                           422, // apps need expires_at
		`{"principal_id":"` + bobID + `","role":"caregiver","can_write":true}`:    422,
		`{"principal_id":"00000000-0000-0000-0000-000000000009","role":"viewer"}`: 422,
	} {
		if w := do(alice, "POST", base+"/grants", body); w.Code != want {
			t.Errorf("grant %s = %d %s", body, w.Code, w.Body)
		}
	}
	w = do(alice, "POST", base+"/grants", `{"principal_id":"`+bobID+`","role":"viewer"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("grant viewer = %d %s", w.Code, w.Body)
	}
	viewerGrant := field(w, "grant_id")

	// A viewer reads, cannot write, and cannot pass access on
	if w := do(bob, "GET", base+"/facts", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "Asthma") {
		t.Errorf("viewer read = %d", w.Code)
	}
	if w := do(bob, "POST", base+"/facts", `{"facts":[]}`); w.Code != http.StatusForbidden {
		t.Errorf("viewer write = %d", w.Code)
	}
	if w := do(bob, "POST", base+"/grants", `{"principal_id":"`+bobID+`","role":"viewer"}`); w.Code != http.StatusForbidden {
		t.Errorf("viewer grant = %d", w.Code)
	}
	if w := do(bob, "GET", base+"/access-log", ""); w.Code != http.StatusForbidden {
		t.Errorf("viewer access log = %d", w.Code)
	}
	if w := do(bob, "GET", "/v1/patients", ""); !strings.Contains(w.Body.String(), `"role":"viewer"`) {
		t.Errorf("bob's records = %s", w.Body)
	}

	// Row-level security: a principal sees only its own grants, and no record rows
	var visible, patients int
	err := e.db.WithPrincipal(ctx, bobID, func(tx db.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM access_grant`).Scan(&visible); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT COUNT(*) FROM patient`).Scan(&patients)
	})
	if err != nil || visible != 1 || patients != 0 {
		t.Errorf("principal view: grants %d, patients %d, %v", visible, patients, err)
	}

	// Every read is logged, with the grant it used; the owner reads the log
	w = do(alice, "GET", base+"/access-log", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"actor":"principal:`+bobID+`"`) ||
		!strings.Contains(w.Body.String(), `"grant_id":"`+viewerGrant+`"`) ||
		!strings.Contains(w.Body.String(), `"resource":"GET /v1/patients/{patient_id}/facts"`) {
		t.Errorf("access log = %d %s", w.Code, w.Body)
	}
	// The log is append-only
	err = e.db.WithTenant(ctx, tenantOf(t, e, record), func(tx db.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE access_log SET actor = 'x'`)
		return err
	})
	if err == nil {
		t.Error("access_log was updated")
	}

	// A read that cannot be logged is refused
	if _, err := e.db.Exec(ctx, `REVOKE INSERT ON access_log FROM noemr_app`); err != nil {
		t.Fatal(err)
	}
	refused := do(alice, "GET", base+"/facts", "")
	if _, err := e.db.Exec(ctx, `GRANT INSERT ON access_log TO noemr_app`); err != nil {
		t.Fatal(err)
	}
	if refused.Code != http.StatusInternalServerError || strings.Contains(refused.Body.String(), "Asthma") {
		t.Errorf("read without a log entry = %d %s", refused.Code, refused.Body)
	}

	// Ending a grant takes effect on the next request
	if w := do(alice, "POST", base+"/grants/"+viewerGrant+"/revocation", ""); w.Code != http.StatusCreated {
		t.Fatalf("revoke = %d %s", w.Code, w.Body)
	}
	if w := do(bob, "GET", base+"/facts", ""); w.Code != http.StatusNotFound {
		t.Errorf("read after revocation = %d", w.Code)
	}
	if w := do(alice, "POST", base+"/grants/"+viewerGrant+"/revocation", ""); w.Code != http.StatusConflict {
		t.Errorf("second revocation = %d", w.Code)
	}
	if w := do(alice, "GET", base+"/grants", ""); !strings.Contains(w.Body.String(), `"revoked_at"`) {
		t.Errorf("grant list hides ended grants: %s", w.Body)
	}

	// An app grant ends at its expiry
	past := do(alice, "POST", base+"/grants", `{"principal_id":"`+bobID+`","role":"app","expires_at":"2020-01-01T00:00:00Z"}`)
	if past.Code != 422 {
		t.Errorf("expired app grant = %d", past.Code)
	}

	// A system key of another organization cannot see the record
	other, _ := svc.Onboard(ctx, &models.Tenant{Name: "Other Clinic", OrgType: models.OrgClinic}, "default", []string{"read"})
	if w := do(other.APIKey, "GET", base+"/facts", ""); w.Code != http.StatusNotFound {
		t.Errorf("other organization's key = %d", w.Code)
	}

	// Claiming: Carol starts a record for Dave as custodian; Dave claims it
	carol, dave, eve := issuer.token("carol", "noemr-test", time.Hour), issuer.token("dave", "noemr-test", time.Hour), issuer.token("eve", "noemr-test", time.Hour)
	w = do(carol, "POST", "/v1/patients", `{"role":"custodian","legal_authority":"power of attorney"}`)
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"claimed":false`) {
		t.Fatalf("custodian record = %d %s", w.Code, w.Body)
	}
	daveRecord := "/v1/patients/" + field(w, "patient_id")
	if w := do(dave, "POST", daveRecord+"/claim/invitations", ""); w.Code != http.StatusNotFound {
		t.Errorf("invite without a grant = %d", w.Code)
	}
	w = do(carol, "POST", daveRecord+"/claim/invitations", "")
	token := field(w, "token")
	if w.Code != http.StatusCreated || !strings.HasPrefix(token, "nmc_") {
		t.Fatalf("invite = %d %s", w.Code, w.Body)
	}
	var stored int
	e.db.QueryRow(ctx, `SELECT COUNT(*) FROM claim_invitation WHERE token_hash = $1`, token).Scan(&stored)
	if stored != 0 {
		t.Error("the claim token is stored in clear")
	}
	if w := do(carol, "POST", daveRecord+"/claim", `{"token":"`+token+`"}`); w.Code != http.StatusForbidden {
		t.Errorf("custodian accepts own invitation = %d", w.Code)
	}
	if w := do(dave, "POST", daveRecord+"/claim/confirmation", ""); w.Code != http.StatusNotFound {
		t.Errorf("owner confirms = %d", w.Code)
	}
	if w := do(carol, "POST", daveRecord+"/claim/confirmation", ""); w.Code != http.StatusConflict {
		t.Errorf("confirm before acceptance = %d", w.Code)
	}
	if w := do(dave, "POST", base+"/claim", `{"token":"`+token+`"}`); w.Code != http.StatusNotFound {
		t.Errorf("token on another record = %d", w.Code)
	}
	if w := do(dave, "POST", daveRecord+"/claim", `{"token":"`+token+`"}`); w.Code != http.StatusAccepted {
		t.Fatalf("accept = %d %s", w.Code, w.Body)
	}
	if w := do(eve, "POST", daveRecord+"/claim", `{"token":"`+token+`"}`); w.Code != http.StatusNotFound {
		t.Errorf("token used twice = %d", w.Code)
	}
	if w := do(dave, "GET", daveRecord+"/facts", ""); w.Code != http.StatusNotFound {
		t.Errorf("read before confirmation = %d", w.Code)
	}
	if w := do(carol, "POST", daveRecord+"/claim/confirmation", ""); w.Code != http.StatusCreated {
		t.Fatalf("confirm = %d %s", w.Code, w.Body)
	}
	if w := do(dave, "GET", "/v1/patients", ""); !strings.Contains(w.Body.String(), `"role":"owner"`) || !strings.Contains(w.Body.String(), `"claimed":true`) {
		t.Errorf("dave's records = %s", w.Body)
	}
	if w := do(carol, "GET", daveRecord+"/facts", ""); w.Code != http.StatusNotFound {
		t.Errorf("custodian after claim = %d", w.Code)
	}
	if w := do(dave, "GET", daveRecord+"/facts", ""); w.Code != 200 {
		t.Errorf("owner after claim = %d", w.Code)
	}
}

// tenantOf returns the organization behind a record, read as the schema owner
func tenantOf(t *testing.T, e *env, patientID string) string {
	t.Helper()
	var id string
	if err := e.db.QueryRow(context.Background(), `SELECT tenant_id::text FROM patient WHERE id = $1`, patientID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// staleToken is valid now, for a person who authenticated at authTime
func (s *signer) staleToken(subject string, authTime time.Time) string {
	s.t.Helper()
	now := time.Now()
	raw, err := jwt.Signed(s.sig).Claims(jwt.Claims{Issuer: testIssuer, Subject: subject, Audience: jwt.Audience{"noemr-test"},
		IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(time.Hour))}).
		Claims(map[string]interface{}{"auth_time": authTime.Unix()}).Serialize()
	if err != nil {
		s.t.Fatal(err)
	}
	return raw
}
