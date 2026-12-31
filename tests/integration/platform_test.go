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
	"github.com/no-emr/platform/internal/mcp"
	"github.com/no-emr/platform/internal/tenant"
	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/models"
	"github.com/no-emr/platform/pkg/storage"
	"github.com/no-emr/platform/pkg/vault"
)

type capturingProducer struct{ msgs [][]byte }

func (p *capturingProducer) Publish(_ context.Context, _ string, _, v []byte) error {
	p.msgs = append(p.msgs, v)
	return nil
}
func (p *capturingProducer) PublishBatch(context.Context, string, []bus.Message) error {
	return nil
}
func (p *capturingProducer) Close() error { return nil }

func TestOnboardingAndKeys(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	svc := tenant.NewService(tenant.NewStore(e.db)).WithKeys(e.vault)

	onboarded, err := svc.Onboard(ctx, &models.Tenant{Name: "Integration Clinic", OrgType: models.OrgClinic}, "default", []string{"ingest", "read"})
	if err != nil {
		t.Fatalf("onboard: %v", err)
	}
	tenantID := onboarded.Tenant.ID

	store := tenant.NewStore(e.db)
	p, err := store.Authenticate(ctx, onboarded.APIKey)
	if err != nil || p.TenantID != tenantID || strings.Join(p.Scopes, ",") != "ingest,read" {
		t.Fatalf("authenticate = %+v, %v", p, err)
	}
	if _, err := store.Authenticate(ctx, onboarded.APIKey+"x"); !errors.Is(err, tenant.ErrNotFound) {
		t.Errorf("wrong key error = %v", err)
	}

	// The organization type cannot change
	changed := *onboarded.Tenant
	changed.OrgType = models.OrgPharmacy
	var verr *tenant.ValidationError
	if _, err := svc.Update(ctx, &changed); !errors.As(err, &verr) {
		t.Errorf("org_type change error = %v", err)
	}
	moved := onboarded.Tenant

	// Suspending the tenant stops its keys
	moved.Status = models.TenantStatusSuspended
	if _, err := svc.Update(ctx, moved); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Authenticate(ctx, onboarded.APIKey); !errors.Is(err, tenant.ErrNotFound) {
		t.Errorf("suspended tenant key error = %v", err)
	}

	// Revocation
	moved.Status = models.TenantStatusActive
	svc.Update(ctx, moved)
	key2, info, err := svc.CreateAPIKey(ctx, tenantID, "mcp", []string{"read", "write"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RevokeAPIKey(ctx, tenantID, info.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Authenticate(ctx, key2); !errors.Is(err, tenant.ErrNotFound) {
		t.Errorf("revoked key error = %v", err)
	}
	keys, _ := svc.ListAPIKeys(ctx, tenantID)
	if len(keys) != 2 || keys[1].RevokedAt == nil {
		t.Errorf("keys = %+v", keys)
	}
}

func TestIngestAPIEndToEnd(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	gin.SetMode(gin.TestMode)
	tenants := tenant.NewStore(e.db)
	svc := tenant.NewService(tenants)
	onboarded, err := svc.Onboard(ctx, &models.Tenant{Name: "API Clinic", OrgType: models.OrgClinic}, "default", []string{"ingest", "read", "write"})
	if err != nil {
		t.Fatal(err)
	}
	fs, _ := storage.NewFileStore(t.TempDir())
	producer := &capturingProducer{}
	server := api.NewServer(api.Deps{Tenants: svc, Keys: tenants, Access: access.NewService(e.db, svc), Patients: e.patients, Sources: e.sources, Facts: e.facts, Records: e.tools,
		Writer: ingest.NewWriteService(e.db, e.facts, e.ontology), Artifacts: vault.NewArtifactStore(fs, e.vault), Producer: producer, MaxUploadBytes: 1 << 20})
	do := func(method, path string, body []byte, contentType string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+onboarded.APIKey)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		w := httptest.NewRecorder()
		server.Handler().ServeHTTP(w, req)
		return w
	}

	w := do("POST", "/v1/patients", []byte(`{"identifiers":[{"kind":"mrn","value":"MRN-77"},{"kind":"email","value":"P@Example.com"}],"date_of_birth":"1962-01-01","sex":"female"}`), "application/json")
	if w.Code != http.StatusCreated {
		t.Fatalf("create patient = %d %s", w.Code, w.Body)
	}
	var patient struct {
		PatientID string `json:"patient_id"`
	}
	json.Unmarshal(w.Body.Bytes(), &patient)
	again := do("POST", "/v1/patients", []byte(`{"identifiers":[{"kind":"email","value":"p@example.com"}]}`), "application/json")
	if again.Code != http.StatusOK || !strings.Contains(again.Body.String(), patient.PatientID) {
		t.Errorf("resolve by second identifier = %d %s", again.Code, again.Body)
	}

	facts := []byte(`{"label":"lab feed","facts":[
		{"id":"acn_lab_001","fact_type":"FACT_LAB","raw_name":"eGFR 41","data":{"test_name":"eGFR","value":41,"unit":"mL/min/1.73m2","collection_date":"2026-09-01"},
		 "tags":["FACT_LAB","LAB_RENAL_FUNCTION","ORGAN_RENAL"],"confidence":1},
		{"id":"acn_cond_001","fact_type":"FACT_CONDITION","raw_name":"CKD stage 3","assertion":"present","status":"active","tags":["FACT_CONDITION","COND_CKD_STAGE3","ORGAN_RENAL"],"confidence":0.95,
		 "links":[{"target":"acn_lab_001","relationship":"manifested_by"}]}]}`)
	w = do("POST", "/v1/patients/"+patient.PatientID+"/facts", facts, "application/json")
	if w.Code != http.StatusCreated {
		t.Fatalf("record facts = %d %s", w.Code, w.Body)
	}
	var recorded ingest.RecordResult
	json.Unmarshal(w.Body.Bytes(), &recorded)
	if len(recorded.FactIDs) != 2 || recorded.LinksStored != 1 || recorded.ByLocalID["acn_lab_001"] == "" {
		t.Errorf("record result = %+v", recorded)
	}

	// Strict validation: an unknown tag stores nothing
	bad := []byte(`{"facts":[{"fact_type":"FACT_LAB","raw_name":"x","tags":["LAB_NOT_REAL"],"confidence":1}]}`)
	if w := do("POST", "/v1/patients/"+patient.PatientID+"/facts", bad, "application/json"); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("invalid facts = %d %s", w.Code, w.Body)
	}

	doc := do("GET", "/v1/patients/"+patient.PatientID+"/documents/"+recorded.SourceID, nil, "")
	if doc.Code != 200 || !strings.Contains(doc.Body.String(), `"status":"completed"`) || !strings.Contains(doc.Body.String(), `"facts_total":2`) ||
		!strings.Contains(doc.Body.String(), `"summary":"I read the following`) || !strings.Contains(doc.Body.String(), "CKD stage 3") {
		t.Errorf("api_entry document = %d %s", doc.Code, doc.Body)
	}

	png := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, make([]byte, 64)...)
	up := do("POST", "/v1/patients/"+patient.PatientID+"/documents?document_type=lab_pdf&client_ref=feed-42", png, "image/png")
	if up.Code != http.StatusAccepted || len(producer.msgs) != 1 {
		t.Fatalf("upload = %d %s", up.Code, up.Body)
	}
	var queued struct {
		SourceID string `json:"source_id"`
	}
	json.Unmarshal(up.Body.Bytes(), &queued)
	job, err := models.DocumentJobFromJSON(producer.msgs[0])
	if err != nil || job.SourceID != queued.SourceID || job.TenantID != onboarded.Tenant.ID || job.PatientID != patient.PatientID ||
		job.ClientRef != "feed-42" || job.DocumentType != "lab_pdf" || job.MimeType != "image/png" {
		t.Errorf("queued job = %+v %v", job, err)
	}
	pending := do("GET", "/v1/patients/"+patient.PatientID+"/documents/"+queued.SourceID, nil, "")
	if !strings.Contains(pending.Body.String(), `"status":"pending"`) || !strings.Contains(pending.Body.String(), `"client_ref":"feed-42"`) {
		t.Errorf("uploaded document = %s", pending.Body)
	}
	if org := do("GET", "/v1/organization", nil, ""); org.Code != 200 || !strings.Contains(org.Body.String(), onboarded.Tenant.ID) {
		t.Errorf("organization = %d %s", org.Code, org.Body)
	}

	// The original comes back decrypted and unchanged; documents and records are listed
	base := "/v1/patients/" + patient.PatientID
	if got := do("GET", base+"/documents/"+queued.SourceID+"/content", nil, ""); got.Code != 200 || !bytes.Equal(got.Body.Bytes(), png) {
		t.Errorf("original = %d (%d bytes)", got.Code, got.Body.Len())
	}
	if got := do("GET", base+"/documents/"+recorded.SourceID+"/content", nil, ""); got.Code != 404 {
		t.Errorf("structured entry original = %d", got.Code)
	}
	if got := do("GET", base+"/documents", nil, ""); got.Code != 200 || !strings.Contains(got.Body.String(), `"total_count":2`) {
		t.Errorf("documents = %d %s", got.Code, got.Body)
	}
	if got := do("GET", "/v1/patients", nil, ""); got.Code != 200 || !strings.Contains(got.Body.String(), patient.PatientID) {
		t.Errorf("patients = %d %s", got.Code, got.Body)
	}
	if got := do("GET", "/v1/tags?parent_tag=ORGAN_RENAL", nil, ""); got.Code != 200 || !strings.Contains(got.Body.String(), "COND_CKD") {
		t.Errorf("tags = %d", got.Code)
	}

	// Corrections, links and retractions over REST
	lab, cond := recorded.ByLocalID["acn_lab_001"], recorded.ByLocalID["acn_cond_001"]
	corr := do("POST", base+"/facts/"+lab+"/corrections", []byte(`{"reason":"value misread","raw_name":"eGFR 44","data":{"test_name":"eGFR","value":44,"unit":"mL/min/1.73m2"}}`), "application/json")
	if corr.Code != http.StatusCreated {
		t.Fatalf("correction = %d %s", corr.Code, corr.Body)
	}
	var corrected struct {
		FactID string `json:"fact_id"`
	}
	json.Unmarshal(corr.Body.Bytes(), &corrected)
	if again := do("POST", base+"/facts/"+lab+"/corrections", []byte(`{"reason":"again"}`), "application/json"); again.Code != http.StatusConflict {
		t.Errorf("correcting a superseded fact = %d", again.Code)
	}
	link := do("POST", base+"/links", []byte(`{"source_fact_id":"`+cond+`","target_fact_id":"`+corrected.FactID+`","link_type":"manifested_by"}`), "application/json")
	var linked struct {
		LinkID string `json:"link_id"`
	}
	json.Unmarshal(link.Body.Bytes(), &linked)
	if link.Code != http.StatusCreated || linked.LinkID == "" {
		t.Errorf("link = %d %s", link.Code, link.Body)
	}
	if r := do("POST", base+"/links/"+linked.LinkID+"/retraction", []byte(`{"reason":"duplicate"}`), "application/json"); r.Code != http.StatusCreated {
		t.Errorf("retraction = %d %s", r.Code, r.Body)
	}
	if r := do("POST", base+"/links/"+linked.LinkID+"/retraction", []byte(`{"reason":"duplicate"}`), "application/json"); r.Code != http.StatusConflict {
		t.Errorf("second retraction = %d", r.Code)
	}

	// Another tenant's key cannot see this patient or document
	other, _ := svc.Onboard(ctx, &models.Tenant{Name: "Other Clinic", OrgType: models.OrgClinic}, "default", []string{"ingest", "read"})
	req := httptest.NewRequest("GET", "/v1/patients/"+patient.PatientID+"/documents/"+queued.SourceID+"/content", nil)
	req.Header.Set("Authorization", "Bearer "+other.APIKey)
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("cross-tenant document = %d", rec.Code)
	}
}

func TestWriteServiceAndMCPWrites(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tenantID := createTenant(t, e)
	patientID, _, _ := e.patients.ResolveByIdentifier(ctx, tenantID, "phone", "15550100011")
	writer := ingest.NewWriteService(e.db, e.facts, e.ontology)
	tools := mcp.NewTools(e.facts, e.patients, e.ontology).WithWriter(writer)
	agent := mcp.Session{TenantID: tenantID, Scopes: []string{"read", "write"}, ActorID: "key:agent-1"}

	med, terr := tools.RecordFact(ctx, agent, mcp.RecordFactInput{PatientID: patientID, FactType: "FACT_MEDICATION",
		RawName: "Lisinopril 10mg daily", Assertion: "present", Status: "active", Data: map[string]interface{}{"drug_name_raw": "Lisinopril", "dose_value": 10.0, "dose_unit": "mg"},
		Tags: []string{"FACT_MEDICATION", "MEDCLASS_ACE_INHIBITOR"}, Confidence: 0.9, Date: "2026-08-01"})
	if terr != nil {
		t.Fatalf("record med: %+v", terr)
	}
	cond, terr := tools.RecordFact(ctx, agent, mcp.RecordFactInput{PatientID: patientID, FactType: "FACT_CONDITION",
		RawName: "Hypertension", Assertion: "present", Tags: []string{"FACT_CONDITION", "COND_HYPERTENSION"}, Confidence: 0.95,
		Links: []mcp.LinkInput{{TargetFactID: med.FactID, Relationship: "treated_by"}}})
	if terr != nil || cond.LinksStored != 1 {
		t.Fatalf("record condition with inverse link: %+v %+v", cond, terr)
	}

	// The inverse name was stored canonically: med indicated_for condition
	got, _ := tools.GetRelatedFacts(ctx, tenantID, mcp.GetRelatedFactsInput{PatientID: patientID, FactID: med.FactID, Direction: "outgoing"})
	if len(got.Links) != 1 || got.Links[0].LinkType != "indicated_for" || got.Links[0].Origin != "agent" {
		t.Fatalf("links = %+v", got.Links)
	}
	linkID := got.Links[0].LinkID

	// recorded_by is stored
	var recordedBy string
	e.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT recorded_by FROM patient_fact WHERE fact_id = $1`, med.FactID).Scan(&recordedBy)
	})
	if recordedBy != "key:agent-1" {
		t.Errorf("recorded_by = %q", recordedBy)
	}

	// Strict validation: nothing stored for an unknown tag
	_, terr = tools.RecordFact(ctx, agent, mcp.RecordFactInput{PatientID: patientID, FactType: "FACT_SYMPTOM", RawName: "cough",
		Tags: []string{"SYMPTOM_COUGHING_FIT"}, Confidence: 0.9})
	if terr == nil || terr.Code != mcp.CodeInvalidTag {
		t.Errorf("unknown tag error = %+v", terr)
	}
	// Disallowed endpoint types
	_, terr = tools.LinkFacts(ctx, agent, mcp.LinkFactsInput{PatientID: patientID, SourceFactID: cond.FactID, TargetFactID: med.FactID, LinkType: "indicated_for"})
	if terr == nil || terr.Code != mcp.CodeInvalidLink {
		t.Errorf("bad link error = %+v", terr)
	}

	// Correction: the link follows the new version; correcting the old version again conflicts
	clinician := mcp.Session{TenantID: tenantID, Scopes: []string{"write", "clinician"}, ActorID: "key:dr-1"}
	corrected, terr := tools.CorrectFact(ctx, clinician, mcp.CorrectFactInput{PatientID: patientID, FactID: med.FactID,
		Reason: "dose is 20mg", RawName: "Lisinopril 20mg daily", Data: map[string]interface{}{"drug_name_raw": "Lisinopril", "dose_value": 20.0, "dose_unit": "mg"}})
	if terr != nil {
		t.Fatalf("correct: %+v", terr)
	}
	versions, _ := e.facts.FactsByID(ctx, tenantID, patientID, []string{corrected.FactID})
	if len(versions) != 1 || versions[0].TS.UTC().Format("2006-01-02") != "2026-08-01" || versions[0].TSSource != clinical.TSStated ||
		versions[0].Assertion != clinical.AssertionPresent || versions[0].Status != clinical.StatusActive ||
		len(versions[0].Tags) == 0 || versions[0].Confidence == 0 {
		t.Errorf("corrected fact did not keep time, envelope, tags and confidence: %+v", versions)
	}
	if _, terr := tools.CorrectFact(ctx, clinician, mcp.CorrectFactInput{PatientID: patientID, FactID: corrected.FactID, Reason: " "}); terr == nil || terr.Code != mcp.CodeInvalidFact {
		t.Errorf("correction without a reason = %+v", terr)
	}
	followed, _ := tools.GetRelatedFacts(ctx, tenantID, mcp.GetRelatedFactsInput{PatientID: patientID, FactID: corrected.FactID})
	if len(followed.Links) != 1 {
		t.Errorf("link did not follow correction: %+v", followed.Links)
	}
	if _, terr := tools.CorrectFact(ctx, clinician, mcp.CorrectFactInput{PatientID: patientID, FactID: med.FactID, Reason: "again"}); terr == nil || terr.Code != mcp.CodeConflict {
		t.Errorf("double correction = %+v", terr)
	}

	// link_facts is idempotent; retract removes the link from queries, a second retract conflicts
	again, terr := tools.LinkFacts(ctx, clinician, mcp.LinkFactsInput{PatientID: patientID, SourceFactID: corrected.FactID,
		TargetFactID: cond.FactID, LinkType: "indicated_for"})
	if terr != nil || again["link_id"] != linkID {
		t.Errorf("re-link = %+v %+v (want %s)", again, terr, linkID)
	}
	if _, terr := tools.RetractLink(ctx, clinician, mcp.RetractLinkInput{PatientID: patientID, LinkID: linkID, Reason: "not the indication"}); terr != nil {
		t.Fatalf("retract: %+v", terr)
	}
	after, _ := tools.GetRelatedFacts(ctx, tenantID, mcp.GetRelatedFactsInput{PatientID: patientID, FactID: corrected.FactID})
	if len(after.Links) != 0 {
		t.Errorf("retracted link still visible: %+v", after.Links)
	}
	if _, terr := tools.RetractLink(ctx, clinician, mcp.RetractLinkInput{PatientID: patientID, LinkID: linkID, Reason: "again"}); terr == nil || terr.Code != mcp.CodeConflict {
		t.Errorf("double retract = %+v", terr)
	}

	// Writes to another tenant's patient are refused
	other := mcp.Session{TenantID: createTenant(t, e), Scopes: []string{"write"}, ActorID: "key:x"}
	if _, terr := tools.RecordFact(ctx, other, mcp.RecordFactInput{PatientID: patientID, FactType: "FACT_CONDITION", RawName: "x",
		Tags: []string{"FACT_CONDITION"}, Confidence: 1}); terr == nil || terr.Code != mcp.CodePatientNotFound {
		t.Errorf("cross-tenant write = %+v", terr)
	}
}
