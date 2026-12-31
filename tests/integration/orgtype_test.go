//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/api"
	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/tenant"
	"github.com/no-emr/platform/pkg/models"
	"github.com/no-emr/platform/pkg/storage"
	"github.com/no-emr/platform/pkg/vault"
)

// TestCareOrgTypes: organization types are stored and immutable, the clinician
// scope is limited to providers, and an individual record holds only its owner
// (database trigger, API and onboarding with a first patient).
func TestCareOrgTypes(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	gin.SetMode(gin.TestMode)
	tenants := tenant.NewStore(e.db)
	svc := tenant.NewService(tenants)

	// A tenant onboarded without a type is a personal record; a pharmacy keeps its type
	personal, err := svc.Onboard(ctx, &models.Tenant{Name: "My Record"}, "default", []string{"read"})
	if err != nil || personal.Tenant.OrgType != models.OrgIndividual {
		t.Fatalf("default = %+v, %v", personal, err)
	}
	// So does a row inserted without one
	var dbDefault string
	if err := e.db.QueryRow(ctx, `INSERT INTO tenants (name) VALUES ('Raw') RETURNING org_type`).Scan(&dbDefault); err != nil || dbDefault != "individual" {
		t.Errorf("column default = %q, %v", dbDefault, err)
	}
	pharmacy, err := svc.Onboard(ctx, &models.Tenant{Name: "Corner Pharmacy", OrgType: models.OrgPharmacy}, "default", []string{"ingest", "clinician"})
	if err != nil || pharmacy.Tenant.OrgType != models.OrgPharmacy {
		t.Fatalf("pharmacy = %+v, %v", pharmacy, err)
	}
	if got, _ := svc.Get(ctx, pharmacy.Tenant.ID); got.OrgType != models.OrgPharmacy {
		t.Errorf("stored org_type = %q", got.OrgType)
	}

	// The type cannot change: the service refuses, and so does the database
	changed := *pharmacy.Tenant
	changed.OrgType = models.OrgClinic
	var verr *tenant.ValidationError
	if _, err := svc.Update(ctx, &changed); !errors.As(err, &verr) {
		t.Errorf("org_type change error = %v", err)
	}
	if _, err := e.db.Exec(ctx, `UPDATE tenants SET org_type = 'clinic' WHERE id = $1`, pharmacy.Tenant.ID); err == nil {
		t.Error("database allowed an org_type change")
	}
	// An update that omits the type keeps it
	renamed := *pharmacy.Tenant
	renamed.OrgType, renamed.Name = "", "Corner Pharmacy Ltd"
	if got, err := svc.Update(ctx, &renamed); err != nil || got.OrgType != models.OrgPharmacy {
		t.Errorf("update without org_type = %+v, %v", got, err)
	}

	// Unknown types are refused
	if _, err := svc.Onboard(ctx, &models.Tenant{Name: "X", OrgType: "spa"}, "default", []string{"read"}); !errors.As(err, &verr) {
		t.Errorf("unknown org_type error = %v", err)
	}

	// The clinician scope is only for providers
	if _, err := svc.Onboard(ctx, &models.Tenant{Name: "Family", OrgType: models.OrgCaregiver}, "default", []string{"write", "clinician"}); !errors.As(err, &verr) {
		t.Errorf("caregiver clinician scope error = %v", err)
	}
	family, err := svc.Onboard(ctx, &models.Tenant{Name: "Family", OrgType: models.OrgCaregiver}, "default", []string{"ingest"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.CreateAPIKey(ctx, family.Tenant.ID, "agent", []string{"clinician"}); !errors.As(err, &verr) {
		t.Errorf("caregiver clinician key error = %v", err)
	}
	// A caregiver looks after several people
	for _, mrn := range []string{"child-1", "child-2", "parent-1"} {
		if _, _, err := e.patients.ResolveByIdentifier(ctx, family.Tenant.ID, clinical.IdentifierMRN, mrn); err != nil {
			t.Fatalf("caregiver patient %s: %v", mrn, err)
		}
	}

	// Individual record through the admin API, with its owner created at onboarding
	fs, _ := storage.NewFileStore(t.TempDir())
	server := api.NewServer(api.Deps{Tenants: svc, Access: access.NewService(e.db, svc), Keys: tenants, Patients: e.patients, Sources: e.sources, Facts: e.facts,
		Writer: ingest.NewWriteService(e.db, e.facts, e.ontology), Artifacts: vault.NewArtifactStore(fs, e.vault),
		Producer: &capturingProducer{}, MaxUploadBytes: 1 << 20, AdminTokens: []string{tenant.HashKey("admin-secret")}})
	do := func(method, path, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader([]byte(body)))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.Handler().ServeHTTP(w, req)
		return w
	}

	w := do("POST", "/v1/admin/tenants", "admin-secret", `{"name":"My Health Record","org_type":"individual",
		"api_key":{"label":"me","scopes":["ingest","read","write"]},
		"patient":{"identifiers":[{"kind":"email","value":"owner@example.org"}],"date_of_birth":"1980-02-03","sex":"female"}}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("onboard individual = %d %s", w.Code, w.Body)
	}
	var onboarded struct {
		Tenant    api.TenantView `json:"tenant"`
		APIKey    string         `json:"api_key"`
		PatientID string         `json:"patient_id"`
	}
	json.Unmarshal(w.Body.Bytes(), &onboarded)
	if onboarded.Tenant.OrgType != "individual" || onboarded.PatientID == "" {
		t.Fatalf("individual onboarding = %s", w.Body)
	}

	// The owner resolves to the same patient; nobody else can be added
	if w := do("POST", "/v1/patients", onboarded.APIKey, `{"identifiers":[{"kind":"email","value":"OWNER@example.org"}]}`); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), onboarded.PatientID) {
		t.Errorf("owner lookup = %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/v1/patients", onboarded.APIKey, `{"identifiers":[{"kind":"email","value":"someone@example.org"}]}`); w.Code != http.StatusConflict ||
		!strings.Contains(w.Body.String(), "PATIENT_LIMIT") {
		t.Errorf("second patient = %d %s", w.Code, w.Body)
	}
	// The owner can add another identifier to themselves
	if w := do("POST", "/v1/patients", onboarded.APIKey, `{"identifiers":[{"kind":"email","value":"owner@example.org"},{"kind":"phone","value":"+15550100"}]}`); w.Code != http.StatusOK {
		t.Errorf("add identifier = %d %s", w.Code, w.Body)
	}
	// The trigger holds below the API too
	if _, _, err := e.patients.ResolveByIdentifier(ctx, onboarded.Tenant.ID, clinical.IdentifierMRN, "other"); !errors.Is(err, clinical.ErrPatientLimit) {
		t.Errorf("resolver second patient error = %v", err)
	}

	// The owner records their own facts through the API
	facts := `{"label":"self-reported","facts":[{"fact_type":"FACT_ALLERGY","raw_name":"penicillin - rash","assertion":"present","status":"active",
		"data":{"allergen":"penicillin","reaction":"rash"},"tags":["FACT_ALLERGY","MEDCLASS_PENICILLIN"],"confidence":0.9}]}`
	if w := do("POST", "/v1/patients/"+onboarded.PatientID+"/facts", onboarded.APIKey, facts); w.Code != http.StatusCreated {
		t.Errorf("record facts = %d %s", w.Code, w.Body)
	}

	// Individuals cannot get the clinician scope through the API either
	if w := do("POST", "/v1/admin/tenants", "admin-secret", `{"name":"Me","org_type":"individual","api_key":{"label":"x","scopes":["clinician"]}}`); w.Code != http.StatusBadRequest {
		t.Errorf("individual clinician scope = %d %s", w.Code, w.Body)
	}
}
