package clinical

import (
	"strings"
	"testing"
	"time"
)

func prepareOne(t *testing.T, sourceType string, f Fact) Outcome {
	t.Helper()
	return Prepare(&Extraction{SourceType: sourceType, Facts: []Fact{f}}, loadTestOntology(t),
		PrepareOptions{ReceivedAt: time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)})
}

// Negations are the most dangerous extraction failure: "no chest pain" must never
// become a present symptom, and a fact without polarity is never assumed present.
func TestEnvelope_Polarity(t *testing.T) {
	tests := []struct {
		name          string
		fact          Fact
		wantAssertion string
		wantRejected  bool
	}{
		{"denied symptom via field", Fact{FactType: "FACT_SYMPTOM", RawName: "denies chest pain", Assertion: "absent",
			Tags: []string{"SYMPTOM_CHEST_PAIN"}, Confidence: 0.95}, AssertionAbsent, false},
		{"denied symptom via tag only", Fact{FactType: "FACT_SYMPTOM", RawName: "no fever",
			Tags: []string{"ASSERT_NEGATED"}, Confidence: 0.95}, AssertionAbsent, false},
		{"legacy present=false", Fact{FactType: "FACT_SYMPTOM", RawName: "no cough",
			Data: map[string]interface{}{"present": false}, Confidence: 0.9}, AssertionAbsent, false},
		{"synonym negated", Fact{FactType: "FACT_CONDITION", RawName: "negative for diabetes", Assertion: "negated",
			Confidence: 0.9}, AssertionAbsent, false},
		{"suspected", Fact{FactType: "FACT_CONDITION", RawName: "? pneumonia", Tags: []string{"ASSERT_SUSPECTED"},
			Confidence: 0.6}, AssertionPossible, false},
		{"missing polarity on a symptom", Fact{FactType: "FACT_SYMPTOM", RawName: "chest pain",
			Tags: []string{"SYMPTOM_CHEST_PAIN"}, Confidence: 0.9}, "", true},
		{"missing polarity on an allergy", Fact{FactType: "FACT_ALLERGY", RawName: "penicillin",
			Data: map[string]interface{}{"allergen": "penicillin", "reaction": "rash"}, Confidence: 0.9}, "", true},
		{"contradictory tags", Fact{FactType: "FACT_SYMPTOM", RawName: "chest pain",
			Tags: []string{"ASSERT_PRESENT", "ASSERT_NEGATED"}, Confidence: 0.9}, "", true},
		{"field contradicts tags", Fact{FactType: "FACT_SYMPTOM", RawName: "chest pain", Assertion: "present",
			Tags: []string{"ASSERT_NEGATED"}, Confidence: 0.9}, "", true},
		{"invalid value", Fact{FactType: "FACT_SYMPTOM", RawName: "x", Assertion: "maybe", Confidence: 0.9}, "", true},
		{"measurement defaults present", Fact{FactType: "FACT_LAB", RawName: "HbA1c 7.2%",
			Data: map[string]interface{}{"test_name": "HbA1c", "value": 7.2, "unit": "%"}, Confidence: 1}, AssertionPresent, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := prepareOne(t, SourceClinicalNote, tt.fact)
			if tt.wantRejected {
				if len(out.Facts) != 0 || out.RejectedFacts != 1 {
					t.Fatalf("expected rejection, got %+v (%v)", out.Facts, out.Problems)
				}
				return
			}
			if len(out.Facts) != 1 {
				t.Fatalf("rejected: %v", out.Problems)
			}
			f := out.Facts[0]
			if f.Assertion != tt.wantAssertion {
				t.Errorf("assertion = %q, want %q", f.Assertion, tt.wantAssertion)
			}
			if f.Assertion == AssertionAbsent && !contains(f.Tags, "ASSERT_NEGATED") {
				t.Errorf("absent fact without ASSERT_NEGATED tag: %v", f.Tags)
			}
		})
	}
}

func TestEnvelope_SubjectAndStatus(t *testing.T) {
	tests := []struct {
		name       string
		source     string
		fact       Fact
		wantStatus string
		wantSubj   string
	}{
		{"prescription defaults active", SourcePrescriptionImage, Fact{FactType: "FACT_MEDICATION", RawName: "Metformin 500mg",
			Assertion: "present", Data: map[string]interface{}{"dose_value": 500, "dose_unit": "mg"}, Confidence: 0.95}, StatusActive, SubjectPatient},
		{"note without status is unknown", SourceClinicalNote, Fact{FactType: "FACT_MEDICATION", RawName: "metformin",
			Assertion: "present", Confidence: 0.9}, StatusUnknown, SubjectPatient},
		{"d/c wording", SourceClinicalNote, Fact{FactType: "FACT_MEDICATION", RawName: "aspirin d/c",
			Assertion: "present", Data: map[string]interface{}{"status": "d/c"}, Confidence: 0.9}, StatusStopped, SubjectPatient},
		{"past medication", SourceClinicalNote, Fact{FactType: "FACT_MEDICATION", RawName: "previously on atenolol",
			Assertion: "present", Tags: []string{"TEMP_PAST"}, Confidence: 0.9}, StatusStopped, SubjectPatient},
		{"resolved condition tag", SourceClinicalNote, Fact{FactType: "FACT_CONDITION", RawName: "pneumonia resolved",
			Tags: []string{"ASSERT_RESOLVED"}, Confidence: 0.9}, StatusResolved, SubjectPatient},
		{"family history", SourceClinicalNote, Fact{FactType: "FACT_CONDITION", RawName: "mother has diabetes",
			Tags: []string{"ASSERT_FAMILY_HISTORY", "COND_DIABETES"}, Confidence: 0.9}, StatusUnknown, SubjectFamily},
		{"lab has no status", SourceLabPDF, Fact{FactType: "FACT_LAB", RawName: "Na 140",
			Data: map[string]interface{}{"test_name": "Sodium", "value": 140, "unit": "mmol/L"}, Confidence: 1}, "", SubjectPatient},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := prepareOne(t, tt.source, tt.fact)
			if len(out.Facts) != 1 {
				t.Fatalf("rejected: %v", out.Problems)
			}
			if f := out.Facts[0]; f.Status != tt.wantStatus || f.Subject != tt.wantSubj {
				t.Errorf("status/subject = %q/%q, want %q/%q", f.Status, f.Subject, tt.wantStatus, tt.wantSubj)
			}
		})
	}
	// A status on a type that has none, or an unknown status, refuses the fact
	if out := prepareOne(t, SourceLabPDF, Fact{FactType: "FACT_LAB", RawName: "x", Status: "active", Confidence: 1}); out.RejectedFacts != 1 {
		t.Error("status on a lab accepted")
	}
	if out := prepareOne(t, SourceClinicalNote, Fact{FactType: "FACT_MEDICATION", RawName: "x", Assertion: "present", Status: "paused-ish", Confidence: 1}); out.RejectedFacts != 1 {
		t.Error("unknown medication status accepted")
	}
}

func TestEnvelope_TSSource(t *testing.T) {
	o := loadTestOntology(t)
	received := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	ex := &Extraction{SourceType: SourceLabPDF, DocumentDate: "2026-09-20", Facts: []Fact{
		{FactType: "FACT_LAB", RawName: "K 4.1", Data: map[string]interface{}{"test_name": "Potassium", "value": 4.1, "unit": "mmol/L", "collection_date": "2026-09-18"}, Confidence: 1},
		{FactType: "FACT_LAB", RawName: "Na 139", Data: map[string]interface{}{"test_name": "Sodium", "value": 139, "unit": "mmol/L"}, Confidence: 1},
	}}
	out := Prepare(ex, o, PrepareOptions{ReceivedAt: received})
	if out.Facts[0].TSSource != TSStated || out.Facts[1].TSSource != TSDocument ||
		!out.Facts[1].TS.Equal(time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("ts sources = %s %s %v", out.Facts[0].TSSource, out.Facts[1].TSSource, out.Facts[1].TS)
	}
	ex.DocumentDate = ""
	out = Prepare(ex, o, PrepareOptions{ReceivedAt: received})
	if out.Facts[1].TSSource != TSReceived || !out.Facts[1].TS.Equal(received) {
		t.Errorf("undated fact = %s %v", out.Facts[1].TSSource, out.Facts[1].TS)
	}
}

func TestQuantity_Normalization(t *testing.T) {
	tests := []struct {
		name     string
		fact     Fact
		analyte  string
		norm     float64
		normUnit string
		noNorm   bool
	}{
		{"glucose mg/dL", labFact("Fasting glucose", 126, "mg/dL"), "glucose", 6.994, "mmol/L", false},
		{"glucose mmol/L", labFact("Glucose (F)", 7.0, "mmol/L"), "glucose", 7, "mmol/L", false},
		{"creatinine mg/dL", labFact("Serum Creatinine", 1.5, "mg/dl"), "creatinine", 132.63, "umol/L", false},
		{"creatinine µmol/L", labFact("Creatinine", 120, "µmol/L"), "creatinine", 120, "umol/L", false},
		{"HbA1c IFCC", labFact("HbA1c", 53, "mmol/mol"), "hba1c", 6.999, "%", false},
		{"eGFR", labFact("eGFR (CKD-EPI)", 41, "mL/min/1.73m2"), "egfr", 41, "mL/min/{1.73_m2}", false},
		{"short potassium name", labFact("K", 5.9, "mEq/L"), "potassium", 5.9, "mmol/L", false},
		{"vitamin K is not potassium", labFact("Vitamin K", 1.1, "ng/mL"), "", 0, "", true},
		{"unknown unit", labFact("Glucose", 7, "mg"), "glucose", 0, "", true},
		{"unknown analyte", labFact("Ferritin", 30, "ng/mL"), "", 0, "", true},
		{"temperature F", Fact{FactType: "FACT_VITAL", RawName: "T 101.3F", Tags: []string{"VITAL_TEMPERATURE"},
			Data: map[string]interface{}{"value": 101.3, "unit": "°F"}}, "temperature", 38.5, "Cel", false},
		{"weight lb", Fact{FactType: "FACT_VITAL", RawName: "wt 154 lb", Data: map[string]interface{}{"vital_type": "weight", "value": "154", "unit": "lb"}}, "weight", 69.853, "kg", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := QuantityOf(&tt.fact)
			if q == nil {
				t.Fatal("no quantity")
			}
			if q.Analyte != tt.analyte {
				t.Errorf("analyte = %q, want %q", q.Analyte, tt.analyte)
			}
			if tt.noNorm {
				if q.Normalized != nil {
					t.Errorf("normalized = %v, want none", *q.Normalized)
				}
				return
			}
			if q.Normalized == nil || *q.Normalized != tt.norm || q.NormUnit != tt.normUnit {
				t.Errorf("normalized = %v %s, want %v %s", q.Normalized, q.NormUnit, tt.norm, tt.normUnit)
			}
		})
	}
	// A decimal comma is never guessed at
	if q := QuantityOf(&Fact{FactType: "FACT_LAB", Data: map[string]interface{}{"test_name": "Glucose", "value": "7,2", "unit": "mmol/L"}}); q != nil {
		t.Errorf("decimal comma parsed as %v", *q.Value)
	}
}

func labFact(name string, value float64, unit string) Fact {
	return Fact{FactType: "FACT_LAB", RawName: name, Data: map[string]interface{}{"test_name": name, "value": value, "unit": unit}}
}

func TestSafetyReview(t *testing.T) {
	tests := []struct {
		name   string
		fact   Fact
		reason string
	}{
		{"allergy without reaction", Fact{FactType: "FACT_ALLERGY", RawName: "penicillin", Assertion: "present",
			Data: map[string]interface{}{"allergen": "penicillin"}, Tags: []string{"MEDCLASS_PENICILLIN"}, Confidence: 0.95}, ReviewAllergyNoReaction},
		{"allergy reaction unknown is explicit", Fact{FactType: "FACT_ALLERGY", RawName: "penicillin", Assertion: "present",
			Data: map[string]interface{}{"allergen": "penicillin", "reaction": "unknown"}, Confidence: 0.95}, ""},
		{"NKDA needs no allergen", Fact{FactType: "FACT_ALLERGY", RawName: "NKDA", Assertion: "absent", Confidence: 0.95}, ""},
		{"warfarin without dose", Fact{FactType: "FACT_MEDICATION", RawName: "warfarin", Assertion: "present",
			Data: map[string]interface{}{"drug_name_raw": "warfarin"}, Tags: []string{"MEDCLASS_ANTICOAGULANT_WARFARIN"}, Confidence: 0.9}, ReviewHighAlertNoDose},
		{"insulin sliding scale", Fact{FactType: "FACT_MEDICATION", RawName: "insulin per scale", Assertion: "present",
			Data: map[string]interface{}{"drug_name_raw": "insulin lispro", "dose_text": "sliding scale"}, Tags: []string{"MEDCLASS_INSULIN_RAPID"}, Confidence: 0.9}, ""},
		{"stopped opioid needs no dose", Fact{FactType: "FACT_MEDICATION", RawName: "oxycodone stopped", Assertion: "present", Status: "stopped",
			Data: map[string]interface{}{"drug_name_raw": "oxycodone"}, Tags: []string{"MEDCLASS_OPIOID_STRONG"}, Confidence: 0.9}, ""},
		{"naloxone is not high alert", Fact{FactType: "FACT_MEDICATION", RawName: "naloxone", Assertion: "present",
			Data: map[string]interface{}{"drug_name_raw": "naloxone"}, Tags: []string{"MEDCLASS_OPIOID_ANTAGONIST"}, Confidence: 0.9}, ""},
		{"creatinine without number", Fact{FactType: "FACT_LAB", RawName: "creatinine normal",
			Data: map[string]interface{}{"test_name": "Creatinine", "value_text": "normal"}, Confidence: 0.9}, ReviewRenalValueMissing},
		{"potassium unknown unit", Fact{FactType: "FACT_LAB", RawName: "K 5.9",
			Data: map[string]interface{}{"test_name": "Potassium", "value": 5.9, "unit": "mg"}, Confidence: 0.9}, ReviewSafetyLabUnit},
		{"undated pregnancy status", Fact{FactType: "FACT_OBSERVATION", RawName: "pregnant", Assertion: "present",
			Tags: []string{"DEMO_PREGNANCY_STATUS"}, Confidence: 0.9}, ReviewPregnancyUndated},
		{"dated pregnancy status", Fact{FactType: "FACT_OBSERVATION", RawName: "pregnant, LMP", Assertion: "present",
			Data: map[string]interface{}{"date": "2026-09-01"}, Tags: []string{"DEMO_PREGNANCY_STATUS"}, Confidence: 0.9}, ""},
		{"low-confidence allergy", Fact{FactType: "FACT_ALLERGY", RawName: "sulfa?", Assertion: "present",
			Data: map[string]interface{}{"allergen": "sulfa", "reaction": "rash"}, Confidence: 0.4}, ReviewLowConfidenceSafety},
		{"unrecognized drug", Fact{FactType: "FACT_MEDICATION", RawName: "Tab Xyzol 2mg BD", Assertion: "present",
			Data: map[string]interface{}{"drug_name_raw": "Xyzol"}, Confidence: 0.55}, ReviewLowConfidenceSafety},
		{"a missing drug class is not flagged", Fact{FactType: "FACT_MEDICATION", RawName: "Xyzol", Assertion: "present",
			Data: map[string]interface{}{"drug_name_raw": "Xyzol"}, Confidence: 0.95}, ""},
		{"low-confidence drug", Fact{FactType: "FACT_MEDICATION", RawName: "metformin?", Assertion: "present",
			Data: map[string]interface{}{"drug_name_raw": "metformin"}, Tags: []string{"MEDCLASS_BIGUANIDE"}, Confidence: 0.65}, ReviewLowConfidenceSafety},
		{"stopped drug is not checked", Fact{FactType: "FACT_MEDICATION", RawName: "Xyzol stopped", Assertion: "present", Status: "stopped",
			Data: map[string]interface{}{"drug_name_raw": "Xyzol"}, Confidence: 0.6}, ""},
		{"low-confidence instruction", Fact{FactType: "FACT_INSTRUCTION", RawName: "review after 6 w?", Confidence: 0.6}, ReviewLowConfidenceSafety},
		{"clear instruction", Fact{FactType: "FACT_INSTRUCTION", RawName: "review after 6 weeks", Confidence: 0.9}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := prepareOne(t, SourceClinicalNote, tt.fact)
			if len(out.Facts) != 1 {
				t.Fatalf("rejected: %v", out.Problems)
			}
			got := strings.Join(out.Facts[0].ReviewReasons, ",")
			if got != tt.reason {
				t.Errorf("review reasons = %q, want %q", got, tt.reason)
			}
			if (tt.reason != "") != (out.NeedsReview == 1) {
				t.Errorf("needs review count = %d", out.NeedsReview)
			}
		})
	}
}

func TestHumanSummary_StatesNegatives(t *testing.T) {
	ex := &Extraction{SourceType: SourceClinicalNote, Facts: []Fact{
		{FactType: "FACT_SYMPTOM", RawName: "chest pain", Assertion: "absent", Confidence: 0.95},
		{FactType: "FACT_ALLERGY", RawName: "drugs", Assertion: "absent", Data: map[string]interface{}{"allergen": "drugs"}, Confidence: 0.95},
		{FactType: "FACT_CONDITION", RawName: "pneumonia", Assertion: "possible", Confidence: 0.6},
		{FactType: "FACT_MEDICATION", RawName: "warfarin", Assertion: "present", Tags: []string{"MEDCLASS_ANTICOAGULANT_WARFARIN"},
			Data: map[string]interface{}{"drug_name_raw": "warfarin"}, Confidence: 0.9},
	}}
	out := Prepare(ex, loadTestOntology(t), PrepareOptions{ReceivedAt: time.Now()})
	summary := HumanSummary(SourceClinicalNote, out)
	for _, want := range []string{"no chest pain", "no known allergy (drugs)", "pneumonia (possible)", "needs to be confirmed by your doctor"} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary missing %q:\n%s", want, summary)
		}
	}
}

func TestHumanSummary_StatesAmountPerDose(t *testing.T) {
	// The written strength alone would read as twice the prescribed dose
	ex := &Extraction{SourceType: SourcePrescriptionImage, Facts: []Fact{
		{FactType: "FACT_MEDICATION", RawName: "Ativan 2mg x-x-½", Assertion: "present", Tags: []string{"MEDCLASS_BENZODIAZEPINE"}, Confidence: 0.9,
			Data: map[string]interface{}{"drug_name_raw": "Ativan", "dose_value": 2.0, "dose_unit": "mg", "amount_per_dose": "½ tablet", "frequency": "QHS"}},
		{FactType: "FACT_MEDICATION", RawName: "insulin per scale", Assertion: "present", Tags: []string{"MEDCLASS_INSULIN"}, Confidence: 0.9,
			Data: map[string]interface{}{"drug_name_raw": "insulin", "dose_text": "sliding scale"}},
	}}
	out := Prepare(ex, loadTestOntology(t), PrepareOptions{ReceivedAt: time.Now()})
	summary := HumanSummary(SourcePrescriptionImage, out)
	for _, want := range []string{"Ativan 2 mg, ½ tablet at bedtime", "insulin sliding scale"} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary missing %q:\n%s", want, summary)
		}
	}
}

func TestHumanAmount(t *testing.T) {
	for _, tt := range []struct{ amount, raw, want string }{
		{"0-0-½", "Tab Lorazepam 2 mg 0-0-½", "½ tablet"},
		{"x-x-½", "Ativan 2mg x-x-½", "½ each time"},
		{"2 - 0 - 2", "Cap X 2-0-2", "2 capsules"},
		{"0-0-1/2", "tablet X", "1/2 tablet"},
		{"1-0-½", "Tab X 1-0-½", "1-0-½"},
		{"4 tabs", "Tab X", "4 tabs"},
		{"10 ml", "Syp X", "10 ml"},
		{"1-2 puffs", "inhaler", "1-2 puffs"},
		{"", "Tab X", ""},
	} {
		if got := humanAmount(tt.amount, tt.raw); got != tt.want {
			t.Errorf("humanAmount(%q, %q) = %q, want %q", tt.amount, tt.raw, got, tt.want)
		}
	}
}

func TestPrepare_UnknownDoseOfHighAlertDrug(t *testing.T) {
	o := loadTestOntology(t)
	warfarin := Fact{FactType: "FACT_MEDICATION", RawName: "Tab Warfarin OD", Assertion: "present", Confidence: 0.95,
		Tags: []string{"MEDCLASS_ANTICOAGULANT_WARFARIN"},
		Data: map[string]interface{}{"drug_name_raw": "Warfarin", "dose_text": "not written", "dose_unknown": true, "frequency": "QD"}}
	ex := &Extraction{SourceType: SourcePrescriptionImage, Facts: []Fact{warfarin}}
	out := Prepare(ex, o, PrepareOptions{ReceivedAt: time.Now(), ReviewUnknowns: true})
	if got := strings.Join(out.Facts[0].ReviewReasons, ","); got != ReviewHighAlertDoseUnknown {
		t.Errorf("document: review reasons = %q", got)
	}
	if s := HumanSummary(SourcePrescriptionImage, out); !strings.Contains(s, "Warfarin (dose not stated) once daily") {
		t.Errorf("summary = %s", s)
	}
	// A strict write may state that the dose is unknown
	if out := Prepare(ex, o, PrepareOptions{ReceivedAt: time.Now()}); out.NeedsReview != 0 {
		t.Errorf("strict write: review reasons = %v", out.Facts[0].ReviewReasons)
	}
}

func TestPrepare_UnlistedMedication(t *testing.T) {
	o := loadTestOntology(t)
	ex := &Extraction{SourceType: SourcePrescriptionImage, Facts: []Fact{{FactType: "FACT_MEDICATION", RawName: "taking treatment",
		Assertion: "present", Status: "active", Confidence: 0.9, Data: map[string]interface{}{"drug_unlisted": true}}}}
	out := Prepare(ex, o, PrepareOptions{ReceivedAt: time.Now(), ReviewUnknowns: true})
	if got := strings.Join(out.Facts[0].ReviewReasons, ","); got != ReviewMedicationUnlisted {
		t.Errorf("document: review reasons = %q", got)
	}
	if s := HumanSummary(SourcePrescriptionImage, out); !strings.Contains(s, "other medicines, not named (taking treatment)") {
		t.Errorf("summary = %s", s)
	}
	// A strict write may state it
	if out := Prepare(ex, o, PrepareOptions{ReceivedAt: time.Now()}); out.NeedsReview != 0 {
		t.Errorf("strict write: review reasons = %v", out.Facts[0].ReviewReasons)
	}
}

func TestOntology_CodeMappings(t *testing.T) {
	o := loadTestOntology(t)
	codes := o.Codes("MEDCLASS_ANTICOAGULANT_DOAC")
	if len(codes) != 2 || codes[0].System != "atc" || codes[0].Verified {
		t.Errorf("DOAC codes = %+v", codes)
	}
	if c := o.Codes("COND_DIABETES_TYPE2"); len(c) != 1 || c[0].System != "icd11" || c[0].Code != "5A11" {
		t.Errorf("T2DM codes = %+v", c)
	}
	md := "# T v1.0\n\n| Tag ID | Display Name |\n|---|---|\n| FACT_LAB | Lab |\n\n| Tag | System | Code | Display | Match | Verified |\n|---|---|---|---|---|---|\n| FACT_LAB | snomed | 1 | x | exact | no |\n"
	if _, err := ParseTagMarkdown([]byte(md)); err == nil || !strings.Contains(err.Error(), "unknown code system") {
		t.Errorf("licensed code system accepted: %v", err)
	}
}

func TestDocumentSummary(t *testing.T) {
	facts := []StoredFact{
		{FactType: "FACT_MEDICATION", RawName: "Metformin 500mg BD", Assertion: AssertionPresent, Status: StatusActive, Confidence: 0.95,
			Data: map[string]interface{}{"drug_name_raw": "Metformin", "dose_value": 500.0, "dose_unit": "mg", "frequency": "BID"}},
		{FactType: "FACT_ALLERGY", RawName: "sulfa", Assertion: AssertionPresent, Confidence: 0.9, NeedsReview: true,
			ReviewReasons: []string{ReviewAllergyNoReaction}, Data: map[string]interface{}{"allergen": "sulfa"}},
	}
	got := DocumentSummary(SourcePrescriptionImage, facts, 1)
	for _, want := range []string{"from this prescription", "Metformin", "1 item was unclear", "1 item is unclear or missing an important detail"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "{") {
		t.Errorf("summary contains JSON: %s", got)
	}
	if got := FailedDocumentSummary(SourceLabPDF); !strings.Contains(got, "this lab report") {
		t.Errorf("failed summary = %q", got)
	}
}
