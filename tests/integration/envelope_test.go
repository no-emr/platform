//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/api"
	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/mcp"
	"github.com/no-emr/platform/internal/tenant"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/models"
	"github.com/no-emr/platform/pkg/storage"
	"github.com/no-emr/platform/pkg/vault"
)

// TestFactEnvelope checks the envelope end to end through the extraction path:
// negatives stay out of current state, suspected conditions are separate,
// "no known allergies" differs from "never asked", safety failures are stored
// flagged and surfaced, and units are normalized in the database.
func TestFactEnvelope(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tenantID := createTenant(t, e)
	patientID, _, err := e.patients.ResolveByIdentifier(ctx, tenantID, "phone", "15550100099")
	if err != nil {
		t.Fatal(err)
	}

	// Never asked about allergies: not the same as none
	summary, terr := e.tools.GetPatientSummary(ctx, tenantID, mcp.GetPatientSummaryInput{PatientID: patientID})
	if terr != nil || summary.AllergyStatus != mcp.AllergyNotRecorded {
		t.Fatalf("fresh patient allergy status = %+v %v", summary, terr)
	}

	note := `{"source_type":"clinical_note","document_date":"2026-09-30","facts":[
	 {"id":"acn_sym_001","fact_type":"FACT_SYMPTOM","raw_name":"Denies chest pain","assertion":"absent","tags":["FACT_SYMPTOM","SYMPTOM_CHEST_PAIN","ASSERT_NEGATED"],"confidence":0.95},
	 {"id":"acn_cond_001","fact_type":"FACT_CONDITION","raw_name":"? community acquired pneumonia","assertion":"possible","status":"unknown","tags":["FACT_CONDITION","COND_PNEUMONIA_CAP","ASSERT_SUSPECTED"],"confidence":0.6},
	 {"id":"acn_cond_002","fact_type":"FACT_CONDITION","raw_name":"Atrial fibrillation","assertion":"present","status":"active","tags":["FACT_CONDITION","COND_AFIB"],"confidence":0.95},
	 {"id":"acn_allergy_001","fact_type":"FACT_ALLERGY","raw_name":"NKDA","assertion":"absent","data":{"allergen":"drugs"},"tags":["FACT_ALLERGY"],"confidence":0.95},
	 {"id":"acn_med_001","fact_type":"FACT_MEDICATION","raw_name":"Warfarin","assertion":"present","status":"active","data":{"drug_name_raw":"Warfarin","drug_name_inn":"warfarin"},"tags":["FACT_MEDICATION","MEDCLASS_ANTICOAGULANT_WARFARIN"],"confidence":0.9,
	  "links":[{"target":"acn_cond_002","relationship":"indicated_for"}]},
	 {"id":"acn_med_002","fact_type":"FACT_MEDICATION","raw_name":"Aspirin stopped","assertion":"present","status":"stopped","data":{"drug_name_raw":"Aspirin","drug_name_inn":"acetylsalicylic acid"},"tags":["FACT_MEDICATION","MEDCLASS_ANTIPLATELET_ASPIRIN"],"confidence":0.9},
	 {"id":"acn_lab_001","fact_type":"FACT_LAB","raw_name":"Creatinine 1.5 mg/dL","data":{"test_name":"Creatinine","value":1.5,"unit":"mg/dL","collection_date":"2026-09-29"},"tags":["FACT_LAB","LAB_RENAL_FUNCTION"],"confidence":1},
	 {"id":"acn_lab_002","fact_type":"FACT_LAB","raw_name":"INR 2.4","data":{"test_name":"INR","value":2.4},"tags":["FACT_LAB","LAB_COAGULATION"],"confidence":1},
	 {"id":"acn_sym_002","fact_type":"FACT_SYMPTOM","raw_name":"chest tightness","tags":["FACT_SYMPTOM"],"confidence":0.9}
	]}`
	received := time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC)
	_, outcome := ingestWithRefs(t, e, tenantID, patientID, note, received, nil)
	// The last symptom has no polarity: rejected, never stored as present
	if outcome.RejectedFacts != 1 || len(outcome.Facts) != 8 || outcome.NeedsReview != 1 {
		t.Fatalf("outcome: rejected %d stored %d review %d (%v)", outcome.RejectedFacts, len(outcome.Facts), outcome.NeedsReview, outcome.Problems)
	}

	// Default queries exclude the denied symptom; an assertion filter finds it
	facts, _ := e.tools.GetFacts(ctx, tenantID, mcp.GetFactsInput{PatientID: patientID, FactTypes: []string{"FACT_SYMPTOM"}})
	if len(facts.Facts) != 0 {
		t.Errorf("denied symptom returned by default: %+v", facts.Facts)
	}
	facts, _ = e.tools.GetFacts(ctx, tenantID, mcp.GetFactsInput{PatientID: patientID, Assertions: []string{"absent"}})
	if len(facts.Facts) != 2 {
		t.Errorf("absent facts = %d, want 2 (chest pain, NKDA)", len(facts.Facts))
	}

	summary, terr = e.tools.GetPatientSummary(ctx, tenantID, mcp.GetPatientSummaryInput{PatientID: patientID})
	if terr != nil {
		t.Fatal(terr)
	}
	names := func(vs []mcp.FactView) string {
		var out []string
		for _, v := range vs {
			out = append(out, v.RawName)
		}
		return strings.Join(out, "|")
	}
	if got := names(summary.Sections["conditions"]); got != "Atrial fibrillation" {
		t.Errorf("active conditions = %s", got)
	}
	if got := names(summary.Sections["possible_conditions"]); got != "? community acquired pneumonia" {
		t.Errorf("possible conditions = %s", got)
	}
	if got := names(summary.Sections["medications"]); got != "Warfarin" {
		t.Errorf("current medications = %s (stopped aspirin must be excluded)", got)
	}
	if summary.AllergyStatus != mcp.AllergyNoneKnown || len(summary.Sections["allergies"]) != 0 {
		t.Errorf("allergy status = %s allergies = %s", summary.AllergyStatus, names(summary.Sections["allergies"]))
	}
	if len(summary.NeedsReview) != 1 || summary.NeedsReview[0].RawName != "Warfarin" ||
		summary.NeedsReview[0].ReviewReasons[0] != clinical.ReviewHighAlertNoDose {
		t.Errorf("needs review = %+v", summary.NeedsReview)
	}

	// Units: verbatim and normalized, queryable in SQL; the time source is recorded
	var valueNum, valueNorm float64
	var unitRaw, unitNorm, analyte, tsSource string
	err = e.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT value_num, unit_raw, value_norm, unit_norm, analyte, ts_source FROM patient_fact
			WHERE tenant_id = $1 AND patient_id = $2 AND analyte = 'creatinine'`, tenantID, patientID).
			Scan(&valueNum, &unitRaw, &valueNorm, &unitNorm, &analyte, &tsSource)
	})
	if err != nil || valueNum != 1.5 || unitRaw != "mg/dL" || valueNorm != 132.63 || unitNorm != "umol/L" || tsSource != clinical.TSStated {
		t.Errorf("creatinine = %v %s %v %s %s %s (%v)", valueNum, unitRaw, valueNorm, unitNorm, analyte, tsSource, err)
	}
	var inrSource string
	e.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT ts_source FROM patient_fact WHERE tenant_id = $1 AND analyte = 'inr'`, tenantID).Scan(&inrSource)
	})
	if inrSource != clinical.TSDocument {
		t.Errorf("INR ts_source = %s, want document", inrSource)
	}

	// The database enforces the envelope even for writes that bypass the service
	err = e.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		_, err := e.facts.InsertFacts(ctx, tx, tenantID, patientID, mustSourceOf(t, e, tenantID, facts.Facts[0].FactID), []clinical.NewFact{{
			TS: received, FactType: "FACT_LAB", RawName: "bad", Tags: []string{"FACT_LAB"}, Confidence: 1,
			Assertion: "present", Status: "active"}})
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "patient_fact_status_check") {
		t.Errorf("status on a lab accepted by the database: %v", err)
	}

	// Phone identifiers are stored in E.164: the same number in another format resolves to the same patient
	again, created, err := e.patients.ResolveByIdentifier(ctx, tenantID, "phone", "+1 (555) 010-0099")
	if err != nil || created || again != patientID {
		t.Errorf("E.164 resolution = %s created=%v err=%v", again, created, err)
	}

	// Code mappings are seeded and returned with tags
	tags, _ := e.tools.ListTags(mcp.ListTagsInput{Search: "COND_DIABETES_TYPE2"})
	if len(tags.Tags) == 0 || len(tags.Tags[0].Codes) == 0 || tags.Tags[0].Codes[0].Code != "5A11" {
		t.Errorf("list_tags codes = %+v", tags.Tags)
	}
	var mapped int
	e.db.QueryRow(ctx, `SELECT COUNT(*) FROM canonical_tag_code WHERE code_system = 'atc'`).Scan(&mapped)
	if mapped == 0 {
		t.Error("canonical_tag_code not seeded")
	}
}

// TestStrictWritesSafetyAndIdempotency covers the API and MCP write paths
func TestStrictWritesSafetyAndIdempotency(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	gin.SetMode(gin.TestMode)
	tenants := tenant.NewStore(e.db)
	svc := tenant.NewService(tenants)
	onboarded, err := svc.Onboard(ctx, &models.Tenant{Name: "Envelope Clinic", OrgType: models.OrgClinic}, "default", []string{"ingest"})
	if err != nil {
		t.Fatal(err)
	}
	fs, _ := storage.NewFileStore(t.TempDir())
	writer := ingest.NewWriteService(e.db, e.facts, e.ontology)
	server := api.NewServer(api.Deps{Tenants: svc, Access: access.NewService(e.db, svc), Keys: tenants, Patients: e.patients, Sources: e.sources, Facts: e.facts,
		Writer: writer, Artifacts: vault.NewArtifactStore(fs, e.vault), Producer: &capturingProducer{}, MaxUploadBytes: 1 << 20})
	do := func(path, body string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, bytes.NewReader([]byte(body)))
		req.Header.Set("Authorization", "Bearer "+onboarded.APIKey)
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		server.Handler().ServeHTTP(w, req)
		return w
	}

	w := do("/v1/patients", `{"identifiers":[{"kind":"phone","value":"0091 98123 45678"}]}`, nil)
	var patient struct {
		PatientID string `json:"patient_id"`
	}
	json.Unmarshal(w.Body.Bytes(), &patient)
	if w.Code != http.StatusCreated {
		t.Fatalf("patient = %d %s", w.Code, w.Body)
	}
	if w := do("/v1/patients", `{"identifiers":[{"kind":"phone","value":"98123 45"}]}`, nil); w.Code != http.StatusBadRequest {
		t.Errorf("national-format phone = %d", w.Code)
	}

	facts := "/v1/patients/" + patient.PatientID + "/facts"
	// Missing polarity and a safety failure are refused with reasons; nothing is stored
	noPolarity := `{"facts":[{"fact_type":"FACT_SYMPTOM","raw_name":"headache","tags":["FACT_SYMPTOM"],"confidence":0.9}]}`
	if w := do(facts, noPolarity, nil); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "assertion is required") {
		t.Errorf("no polarity = %d %s", w.Code, w.Body)
	}
	unsafe := `{"facts":[{"fact_type":"FACT_ALLERGY","raw_name":"penicillin","assertion":"present","data":{"allergen":"penicillin"},"tags":["FACT_ALLERGY","MEDCLASS_PENICILLIN"],"confidence":0.95}]}`
	if w := do(facts, unsafe, nil); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), clinical.ReviewAllergyNoReaction) {
		t.Errorf("allergy without reaction = %d %s", w.Code, w.Body)
	}

	// Idempotent retries: the same key returns the first result and stores nothing new
	good := `{"facts":[{"id":"a1","fact_type":"FACT_ALLERGY","raw_name":"penicillin - hives","assertion":"present","status":"active","data":{"allergen":"penicillin","reaction":"hives"},"tags":["FACT_ALLERGY","MEDCLASS_PENICILLIN"],"confidence":0.95}]}`
	first := do(facts, good, map[string]string{"Idempotency-Key": "feed-42"})
	second := do(facts, good, map[string]string{"Idempotency-Key": "feed-42"})
	var r1, r2 ingest.RecordResult
	json.Unmarshal(first.Body.Bytes(), &r1)
	json.Unmarshal(second.Body.Bytes(), &r2)
	if first.Code != http.StatusCreated || second.Code != http.StatusOK || !r2.Replayed || r1.SourceID != r2.SourceID ||
		len(r2.FactIDs) != 1 || r1.FactIDs[0] != r2.FactIDs[0] || r2.ByLocalID["a1"] != r1.FactIDs[0] {
		t.Errorf("replay: %d %+v / %d %+v", first.Code, r1, second.Code, r2)
	}
	all, total, _ := e.facts.QueryFacts(ctx, clinical.FactQuery{TenantID: onboarded.Tenant.ID, PatientID: patient.PatientID, Limit: 10})
	if total != 1 {
		t.Errorf("facts after replay = %d %+v", total, all)
	}

	// MCP record_fact with an idempotency key
	tools := mcp.NewTools(e.facts, e.patients, e.ontology).WithWriter(writer)
	agent := mcp.Session{TenantID: onboarded.Tenant.ID, Scopes: []string{"read", "write"}, ActorID: "key:agent"}
	in := mcp.RecordFactInput{PatientID: patient.PatientID, FactType: "FACT_SYMPTOM", RawName: "no fever", Assertion: "absent",
		Tags: []string{"FACT_SYMPTOM", "SYMPTOM_FEVER"}, Confidence: 0.9, IdempotencyKey: "call-1"}
	a, terr := tools.RecordFact(ctx, agent, in)
	b, terr2 := tools.RecordFact(ctx, agent, in)
	if terr != nil || terr2 != nil || a.FactID != b.FactID || !b.Replayed {
		t.Errorf("mcp replay = %+v %+v %v %v", a, b, terr, terr2)
	}
	// The same key for another patient conflicts
	otherPatient, _, _ := e.patients.ResolveByIdentifier(ctx, onboarded.Tenant.ID, "mrn", "OTHER-1")
	in.PatientID = otherPatient
	if _, terr := tools.RecordFact(ctx, agent, in); terr == nil || terr.Code != mcp.CodeConflict {
		t.Errorf("key reuse across patients = %+v", terr)
	}
}
