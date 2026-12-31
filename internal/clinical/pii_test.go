package clinical

import (
	"strings"
	"testing"
	"time"
)

func TestRedactText(t *testing.T) {
	tests := []struct {
		in, want string
		changed  bool
	}{
		{"Metformin 500mg BID", "Metformin 500mg BID", false},
		{"eGFR 41 mL/min/1.73m2 on 2026-09-01", "eGFR 41 mL/min/1.73m2 on 2026-09-01", false},
		{"Patient: denies chest pain", "Patient: denies chest pain", false},
		{"LOINC 33914-3, ICD-10 E11.9", "LOINC 33914-3, ICD-10 E11.9", false},
		{"Rx by Dr. Sarah Johnson: amoxicillin", "Rx by [redacted]: amoxicillin", true},
		{"call +91 98123 45678 if worse", "call [redacted] if worse", true},
		{"MRN: 00123456, HbA1c 7.2%", "[redacted], HbA1c 7.2%", true},
		{"accession 2026090112345 creatinine 1.4", "accession [redacted] creatinine 1.4", true},
		{"results sent to ravi@example.com", "results sent to [redacted]", true},
		{"Patient name: Asha Devi, BP 150/90", "[redacted], BP 150/90", true},
	}
	for _, tt := range tests {
		got, changed := redactText(tt.in)
		if got != tt.want || changed != tt.changed {
			t.Errorf("redactText(%q) = %q, %v; want %q, %v", tt.in, got, changed, tt.want, tt.changed)
		}
	}
}

func TestPrepare_KeepsIdentifiersOutOfFacts(t *testing.T) {
	out := prepareOne(t, SourcePrescriptionImage, Fact{FactType: "FACT_MEDICATION", RawName: "Amoxicillin 500mg TID - Dr. Rao",
		Assertion: "present", Confidence: 0.95, Tags: []string{"MEDCLASS_AMINOPENICILLIN"},
		Data: map[string]interface{}{"drug_name_raw": "Amoxicillin", "dose_value": 500, "dose_unit": "mg",
			"prescriber": "Dr. Rao", "patient_name": "Asha", "instructions": "call 9812345678 if rash", "start_date": "2026-09-01"}})
	if len(out.Facts) != 1 {
		t.Fatalf("rejected: %v", out.Problems)
	}
	f := out.Facts[0]
	if _, ok := f.Data["prescriber"]; ok {
		t.Error("prescriber stored on the fact")
	}
	if _, ok := f.Data["patient_name"]; ok {
		t.Error("patient name stored on the fact")
	}
	if strings.Contains(f.RawName, "Rao") || strings.Contains(f.Data["instructions"].(string), "9812345678") {
		t.Errorf("identifying text kept: %q / %v", f.RawName, f.Data["instructions"])
	}
	if f.Data["drug_name_raw"] != "Amoxicillin" || !f.TS.Equal(time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("clinical content lost: %+v", f)
	}
	if out.IdentifyingFieldsRemoved != 2 || out.Redactions != 1 {
		t.Errorf("counts = %d removed, %d redacted", out.IdentifyingFieldsRemoved, out.Redactions)
	}
	for _, p := range out.Problems {
		if strings.Contains(p, "Rao") || strings.Contains(p, "Asha") {
			t.Errorf("problem text leaks an identifier: %s", p)
		}
	}
}
