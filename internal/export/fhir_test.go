package export

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/no-emr/platform/internal/clinical"
)

type fhirFacts struct {
	rows []clinical.StoredFact
	q    []clinical.FactQuery
}

func (f *fhirFacts) QueryFacts(_ context.Context, q clinical.FactQuery) ([]clinical.StoredFact, int, error) {
	f.q = append(f.q, q)
	end := q.Offset + q.Limit
	if end > len(f.rows) {
		end = len(f.rows)
	}
	if q.Offset >= len(f.rows) {
		return nil, len(f.rows), nil
	}
	return f.rows[q.Offset:end], len(f.rows), nil
}

func fv(v float64) *float64 { return &v }

func sampleFacts() []clinical.StoredFact {
	day := time.Date(2026, 3, 4, 10, 0, 0, 0, time.UTC)
	return []clinical.StoredFact{
		{FactID: "c1", FactType: "FACT_CONDITION", RawName: "Type 2 diabetes", Assertion: "present", Status: "active", TS: day, TSSource: "document",
			ExternalCodes: map[string]string{"icd10": "E11", "bogus": "x"}},
		{FactID: "c2", FactType: "FACT_CONDITION", RawName: "Asthma", Assertion: "absent", TS: day, TSSource: "received"},
		{FactID: "a1", FactType: "FACT_ALLERGY", RawName: "Penicillin - rash", Assertion: "present", Data: map[string]interface{}{"allergen": "Penicillin", "reaction": "rash"},
			NeedsReview: true, ReviewReasons: []string{"safety_fact_low_confidence"}},
		{FactID: "a2", FactType: "FACT_ALLERGY", RawName: "No known allergies", Assertion: "absent"},
		{FactID: "m1", FactType: "FACT_MEDICATION", RawName: "Metformin 500mg BD", Assertion: "present", Status: "active",
			Data: map[string]interface{}{"dose_value": 500.0, "dose_unit": "mg", "frequency": "BD"}},
		{FactID: "m2", FactType: "FACT_MEDICATION", RawName: "Warfarin", Assertion: "present", Status: "active", NeedsReview: true, Review: "confirmed"},
		{FactID: "l1", FactType: "FACT_LAB", RawName: "HbA1c", Assertion: "present", Quantity: &clinical.Quantity{Value: fv(7.2), Unit: "%"}, TS: day, TSSource: "stated"},
		{FactID: "l2", FactType: "FACT_VITAL", RawName: "BP", Assertion: "present", Data: map[string]interface{}{"value": "120/80"}},
		{FactID: "i1", FactType: "FACT_IMMUNIZATION", RawName: "Tetanus booster", Assertion: "present"},
		{FactID: "i2", FactType: "FACT_IMMUNIZATION", RawName: "Flu", Assertion: "possible"},
		{FactID: "p1", FactType: "FACT_PROCEDURE", RawName: "Appendectomy", Assertion: "present", TS: day, TSSource: "stated"},
		{FactID: "s1", FactType: "FACT_SYMPTOM", RawName: "Cough", Assertion: "present"},
		{FactID: "f1", FactType: "FACT_CONDITION", RawName: "Mother: diabetes", Assertion: "present", Subject: "family",
			Data: map[string]interface{}{"family_member": "mother", "condition": "Type 2 diabetes"}},
		{FactID: "f2", FactType: "FACT_FAMILY_HISTORY", RawName: "CAD", Assertion: "present", Subject: "family",
			Data: map[string]interface{}{"relative": "father", "onset_age": "58 a", "contributed_to_death": true}, ExternalCodes: map[string]string{"snomed": "53741008"}},
		{FactID: "f3", FactType: "FACT_FAMILY_HISTORY", RawName: "No family history of cancer", Assertion: "absent", Subject: "family"},
		{FactID: "e1", FactType: "FACT_ENCOUNTER", RawName: "Office visit for diabetes follow-up", Assertion: "present",
			Data: map[string]interface{}{"encounter_type": "office_visit", "date": "2026-01-03", "reason": "Follow-up for diabetes"}},
		{FactID: "e2", FactType: "FACT_ENCOUNTER", RawName: "Ward stay", Assertion: "present",
			Data: map[string]interface{}{"encounter_type": "step-down unit", "encounter_status": "finished", "encounter_date": "2025-11"}},
		{FactID: "n1", FactType: "FACT_INSTRUCTION", RawName: "Return in 3 months, repeat A1c", Assertion: "present",
			Data: map[string]interface{}{"instruction_type": "follow_up"}},
		{FactID: "n2", FactType: "FACT_INSTRUCTION", RawName: "Diabetes plan", Assertion: "present",
			Data: map[string]interface{}{"instruction_type": "care_plan", "plan_status": "active", "intent": "order", "activities": []interface{}{"Walk daily", "Foot check"}, "start_date": "2026-01-03"}},
		{FactID: "r1", FactType: "FACT_IMAGING_REPORT", RawName: "Chest X-ray", Assertion: "present",
			Data: map[string]interface{}{"report_status": "final", "conclusion": "No acute findings", "date": "2026-02-01"}},
	}
}

func TestBuildFHIR(t *testing.T) {
	day := time.Date(2026, 3, 4, 10, 0, 0, 0, time.UTC)
	facts := &fhirFacts{rows: sampleFacts()}
	out, err := BuildFHIR(context.Background(), facts, "t1", "pt", day)
	if err != nil {
		t.Fatal(err)
	}
	if q := facts.q[0]; q.TenantID != "t1" || q.PatientID != "pt" || !q.IncludeNegated || q.IncludeSuperseded {
		t.Errorf("query = %+v", q)
	}
	byID := map[string]map[string]interface{}{}
	for _, e := range out.Bundle["entry"].([]interface{}) {
		r := e.(map[string]interface{})["resource"].(map[string]interface{})
		byID[r["id"].(string)] = r
	}
	js := func(id string) string {
		b, _ := json.Marshal(byID[id])
		return string(b)
	}
	cases := []struct {
		id   string
		want []string
		not  []string
	}{
		{"pt", []string{`"resourceType":"Patient"`}, nil},
		{"c1", []string{`"resourceType":"Condition"`, `"text":"Type 2 diabetes"`, `"code":"active"`, `"recordedDate":"2026-03-04"`,
			`{"code":"E11","system":"http://hl7.org/fhir/sid/icd-10"}`}, []string{"verificationStatus", "bogus"}},
		{"c2", []string{`"code":"refuted"`}, []string{"recordedDate", "clinicalStatus"}},
		{"a1", []string{`"resourceType":"AllergyIntolerance"`, `"text":"Penicillin"`, `"code":"active"`, `"manifestation":[{"text":"rash"}]`,
			`Needs review: not confirmed by a person (safety_fact_low_confidence)`}, nil},
		{"m1", []string{`"resourceType":"MedicationStatement"`, `"status":"active"`, `"text":"Metformin 500mg BD"`,
			`"doseQuantity":{"unit":"mg","value":500}`, `"text":"500 mg, BD"`}, nil},
		{"m2", []string{`"status":"active"`}, []string{"note", "dosage"}},
		{"l1", []string{`"resourceType":"Observation"`, `"status":"unknown"`, `"valueQuantity":{"unit":"%","value":7.2}`, `"code":"laboratory"`, `"effectiveDateTime":"2026-03-04"`}, nil},
		{"l2", []string{`"valueString":"120/80"`}, []string{"category"}},
		{"i1", []string{`"status":"completed"`, `"occurrenceString":"date not recorded"`}, nil},
		{"p1", []string{`"resourceType":"Procedure"`, `"status":"unknown"`, `"performedDateTime":"2026-03-04"`}, nil},
		{"f1", []string{`"resourceType":"FamilyMemberHistory"`, `"status":"partial"`, `"relationship":{"text":"mother"}`, `"text":"Type 2 diabetes"`,
			`"patient":{"reference":"urn:uuid:pt"}`}, []string{"subject"}},
		{"f2", []string{`"relationship":{"text":"father"}`, `"onsetString":"58 a"`, `"contributedToDeath":true`, `"code":"53741008"`}, nil},
		{"e1", []string{`"resourceType":"Encounter"`, `"status":"unknown"`, `"code":"AMB"`, `"period":{"start":"2026-01-03"}`,
			`"reasonCode":[{"text":"Follow-up for diabetes"}]`, `"type":[{"text":"Office visit for diabetes follow-up"}]`}, nil},
		{"e2", []string{`"status":"finished"`, `"code":"UNK"`, `{"text":"step-down unit"}`, `"start":"2025-11"`}, nil},
		{"n1", []string{`"resourceType":"CarePlan"`, `"status":"unknown"`, `"intent":"plan"`, `"title":"Return in 3 months, repeat A1c"`}, []string{"activity"}},
		{"n2", []string{`"status":"active"`, `"intent":"order"`, `"description":"Walk daily"`, `"period":{"start":"2026-01-03"}`}, nil},
		{"r1", []string{`"resourceType":"DiagnosticReport"`, `"status":"final"`, `"code":"RAD"`, `"conclusion":"No acute findings"`, `"effectiveDateTime":"2026-02-01"`}, nil},
	}
	for _, c := range cases {
		got := js(c.id)
		if byID[c.id] == nil {
			t.Errorf("%s missing", c.id)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s lacks %s: %s", c.id, w, got)
			}
		}
		for _, n := range c.not {
			if strings.Contains(got, n) {
				t.Errorf("%s has %s: %s", c.id, n, got)
			}
		}
	}
	// Not carried, and counted: no-known-allergies without a coded concept,
	// an immunization of unknown polarity, symptoms, a negative family history
	for _, id := range []string{"a2", "i2", "s1", "f3"} {
		if byID[id] != nil {
			t.Errorf("%s carried: %s", id, js(id))
		}
	}
	want := map[string]int{"FACT_ALLERGY": 1, "FACT_IMMUNIZATION": 1, "FACT_SYMPTOM": 1, "FACT_FAMILY_HISTORY": 1}
	for k, v := range want {
		if out.NotCarried[k] != v {
			t.Errorf("not carried = %v, want %v", out.NotCarried, want)
			break
		}
	}
}

func TestBuildFHIRPages(t *testing.T) {
	rows := make([]clinical.StoredFact, pageSize+3)
	for i := range rows {
		rows[i] = clinical.StoredFact{FactID: "f" + string(rune('a'+i%26)), FactType: "FACT_PROCEDURE", RawName: "x", Assertion: "present"}
	}
	facts := &fhirFacts{rows: rows}
	out, err := BuildFHIR(context.Background(), facts, "t1", "pt", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if n := len(out.Bundle["entry"].([]interface{})); n != pageSize+4 || len(facts.q) != 2 {
		t.Errorf("entries = %d after %d queries", n, len(facts.q))
	}
}

// TestWriteFHIRSample writes the view of every fact in TestBuildFHIR to
// $NOEMR_FHIR_SAMPLE, for the HL7 FHIR validator in CI (make fhir-validate)
func TestWriteFHIRSample(t *testing.T) {
	path := os.Getenv("NOEMR_FHIR_SAMPLE")
	if path == "" {
		t.Skip("NOEMR_FHIR_SAMPLE not set")
	}
	rows := sampleFacts()
	for i := range rows {
		rows[i].FactID = fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1) // fact IDs are UUIDs
	}
	out, err := BuildFHIR(context.Background(), &fhirFacts{rows: rows}, "t1", "0b6b3a0e-3f7c-4c49-9d7e-8f3c2b1a0d11", time.Date(2026, 3, 4, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.MarshalIndent(out.Bundle, "", "  ")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}
