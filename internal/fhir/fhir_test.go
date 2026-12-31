package fhir

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/no-emr/platform/internal/clinical"
)

func prepared(t *testing.T, raw []byte, tags ...map[string][]string) (*Mapped, clinical.Outcome) {
	t.Helper()
	m, err := Map(raw)
	if err != nil {
		t.Fatal(err)
	}
	// What the model adds, as the processor does before Prepare
	for _, byRawName := range tags {
		for i, f := range m.Extraction.Facts {
			m.Extraction.Facts[i].Tags = append(f.Tags, byRawName[f.RawName]...)
		}
	}
	o, err := clinical.LoadOntology("../../ontology/tags.json")
	if err != nil {
		t.Fatal(err)
	}
	return m, clinical.Prepare(m.Extraction, o, clinical.PrepareOptions{ReceivedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), ReviewUnknowns: true})
}

func byName(facts []clinical.NewFact, part string) *clinical.NewFact {
	for i := range facts {
		if strings.Contains(strings.ToLower(facts[i].RawName), part) {
			return &facts[i]
		}
	}
	return nil
}

// TestMapEvalBundle reads the synthetic eval bundle: what each resource
// states, and nothing it does not
func TestMapEvalBundle(t *testing.T) {
	raw, err := os.ReadFile("../../tests/eval/cases/fhir-bundle/document.json")
	if err != nil {
		t.Fatal(err)
	}
	m, out := prepared(t, raw)
	if out.RejectedFacts != 0 || len(out.Facts) != 4 {
		t.Fatalf("facts = %d, rejected %d", len(out.Facts), out.RejectedFacts)
	}
	if m.EnteredInError != 1 || byName(out.Facts, "digoxin") != nil {
		t.Errorf("entered-in-error = %d", m.EnteredInError)
	}
	if m.Extraction.DocumentPatientName != "Ravi Testperson" {
		t.Errorf("name = %q", m.Extraction.DocumentPatientName)
	}
	if strings.Contains(m.Extraction.Notes, "Testperson") {
		t.Error("notes carry the name")
	}
	met := byName(out.Facts, "metformin")
	if met == nil || met.Status != "active" || met.Assertion != "present" || met.Data["dose_value"] != 500.0 || met.Data["dose_unit"] != "mg" ||
		met.Data["frequency"] != "2 per 1 d" || met.Data["dose_text"] != "500 mg twice daily" || met.TSSource != "stated" {
		t.Errorf("metformin = %+v", met)
	}
	if g := byName(out.Facts, "glipizide"); g == nil || g.Status != "stopped" {
		t.Errorf("glipizide = %+v", g)
	}
	a1c := byName(out.Facts, "a1c")
	if a1c == nil || a1c.FactType != "FACT_LAB" || a1c.Quantity == nil || *a1c.Quantity.Value != 7.8 || a1c.Quantity.Unit != "%" ||
		a1c.ExternalCodes["loinc"] != "4548-4" || a1c.TS.Format("2006-01-02") != "2026-01-14" {
		t.Errorf("a1c = %+v", a1c)
	}
	if c := byName(out.Facts, "diabetes"); c == nil || c.Status != "active" || c.Assertion != "present" || c.TS.Format("2006-01-02") != "2020-03-01" {
		t.Errorf("condition = %+v", c)
	}
	for _, f := range out.Facts {
		if f.Confidence != 1 || len(f.ReviewReasons) != 0 {
			t.Errorf("%s: confidence %v, review %v", f.RawName, f.Confidence, f.ReviewReasons)
		}
	}
}

func TestMapCases(t *testing.T) {
	raw := []byte(`{"resourceType":"Bundle","timestamp":"2026-05-02T08:00:00Z","entry":[
	 {"fullUrl":"urn:uuid:med1","resource":{"resourceType":"Medication","code":{"coding":[{"system":"http://www.whocc.no/atc","code":"B01AA03","display":"Warfarin sodium"}]}}},
	 {"resource":{"resourceType":"MedicationStatement","status":"active","medicationReference":{"reference":"urn:uuid:med1"}}},
	 {"resource":{"resourceType":"MedicationStatement","status":"not-taken","medicationCodeableConcept":{"text":"Aspirin"}}},
	 {"resource":{"resourceType":"AllergyIntolerance","clinicalStatus":{"coding":[{"code":"active"}]},"code":{"text":"Peanut"},"reaction":[{"manifestation":[{"text":"Hives"}],"severity":"moderate"}]}},
	 {"resource":{"resourceType":"AllergyIntolerance","verificationStatus":{"coding":[{"code":"refuted"}]},"code":{"text":"Penicillin"}}},
	 {"resource":{"resourceType":"AllergyIntolerance","code":{"text":"Latex"}}},
	 {"resource":{"resourceType":"Condition","verificationStatus":{"coding":[{"code":"provisional"}]},"code":{"coding":[{"system":"http://hl7.org/fhir/sid/icd-10","code":"J45"}]},"onsetDateTime":"2019"}},
	 {"resource":{"resourceType":"Observation","id":"bp1","status":"final","category":[{"coding":[{"code":"vital-signs"}]}],"code":{"text":"Blood pressure"},"effectiveDateTime":"2026-04-30",
	   "component":[{"code":{"text":"Systolic"},"valueQuantity":{"value":128,"unit":"mmHg"}},{"code":{"text":"Diastolic"},"valueQuantity":{"value":82,"code":"mm[Hg]"}}]}},
	 {"resource":{"resourceType":"Observation","code":{"text":"Smoking status"},"category":[{"coding":[{"code":"social-history"}]}],"valueCodeableConcept":{"text":"Never smoker"}}},
	 {"resource":{"resourceType":"Immunization","status":"not-done","vaccineCode":{"text":"Influenza"}}},
	 {"resource":{"resourceType":"Procedure","status":"preparation","code":{"text":"Colonoscopy"}}},
	 {"resource":{"resourceType":"Encounter","status":"finished"}},
	 {"resource":{"resourceType":"Encounter","status":"finished","class":{"code":"AMB","display":"ambulatory"},"type":[{"text":"Office visit"}],
	   "reasonCode":[{"text":"Diabetes review"}],"period":{"start":"2026-04-30T09:00:00Z","end":"2026-04-30T09:20:00Z"}}},
	 {"resource":{"resourceType":"Encounter","status":"planned","type":[{"text":"Follow-up visit"}]}},
	 {"resource":{"resourceType":"CarePlan","status":"active","intent":"plan","title":"Diabetes care plan","period":{"start":"2026-04-30"},
	   "activity":[{"detail":{"description":"HbA1c every 3 months"}},{"detail":{"code":{"text":"Diet counselling"}}}]}},
	 {"resource":{"resourceType":"CarePlan","status":"revoked","title":"Old plan"}},
	 {"resource":{"resourceType":"DiagnosticReport","status":"final","category":[{"coding":[{"system":"http://terminology.hl7.org/CodeSystem/v2-0074","code":"RAD"}]}],
	   "code":{"text":"Chest X-ray"},"effectiveDateTime":"2026-04-29","conclusion":"No acute findings."}},
	 {"resource":{"resourceType":"DiagnosticReport","status":"final","category":[{"coding":[{"code":"LAB"}]}],"code":{"text":"Vitals panel"},"result":[{"reference":"Observation/bp1"}]}},
	 {"resource":{"resourceType":"DiagnosticReport","status":"final","category":[{"coding":[{"code":"LAB"}]}],"code":{"text":"Urine panel"},"conclusion":"Normal"}},
	 {"resource":{"resourceType":"FamilyMemberHistory","status":"completed","relationship":{"text":"mother"},"date":"2026-04-30",
	   "condition":[{"code":{"text":"Breast cancer"},"onsetAge":{"value":52,"unit":"years"}},{"code":{}}]}},
	 {"resource":{"resourceType":"Condition","code":{}}},
	 {"resource":{"resourceType":"Patient","name":[{"use":"usual","given":["Ann"]},{"use":"official","text":"Ann Example"}]}}
	]}`)
	m, out := prepared(t, raw, map[string][]string{"Warfarin sodium": {"MEDCLASS_ANTICOAGULANT"}})
	if m.Extraction.DocumentPatientName != "Ann Example" || m.Extraction.DocumentDate != "2026-05-02" {
		t.Errorf("name %q date %q", m.Extraction.DocumentPatientName, m.Extraction.DocumentDate)
	}
	// Not read, counted: an encounter with no wording, a planned one, a revoked
	// plan, a lab report with a conclusion of its own. The lab report whose
	// results are in the bundle is read through them.
	if m.NotMapped["Encounter"] != 2 || m.NotMapped["Condition"] != 1 || m.NotMapped["CarePlan"] != 1 || m.NotMapped["DiagnosticReport"] != 1 ||
		len(m.NotMapped) != 4 || !strings.Contains(m.Extraction.Notes, "Encounter 2") {
		t.Errorf("not mapped = %v, notes %q", m.NotMapped, m.Extraction.Notes)
	}
	cases := []struct {
		name  string
		check func(f *clinical.NewFact) bool
	}{
		{"warfarin", func(f *clinical.NewFact) bool {
			// A high-alert drug with no dose stated is flagged, never dropped
			return f.ExternalCodes["atc"] == "B01AA03" && f.Status == "active" && len(f.ReviewReasons) > 0
		}},
		{"aspirin", func(f *clinical.NewFact) bool { return f.Assertion == "absent" }},
		{"peanut", func(f *clinical.NewFact) bool {
			return f.Status == "active" && f.Data["reaction"] == "Hives" && f.Data["severity"] == "moderate" && len(f.ReviewReasons) == 0
		}},
		{"penicillin", func(f *clinical.NewFact) bool { return f.Assertion == "absent" }},
		{"latex", func(f *clinical.NewFact) bool {
			return strings.Contains(strings.Join(f.ReviewReasons, ","), "allergy_missing_reaction") && f.Status == "unknown"
		}},
		{"icd10 j45", func(f *clinical.NewFact) bool {
			// A year alone is not a day: no stated date, the bundle's date instead
			return f.Assertion == "possible" && f.TSSource == "document" && f.ExternalCodes["icd10"] == "J45"
		}},
		{"systolic", func(f *clinical.NewFact) bool { return f.FactType == "FACT_VITAL" && *f.Quantity.Value == 128 }},
		{"diastolic", func(f *clinical.NewFact) bool { return f.Quantity.Unit == "mm[Hg]" }},
		{"smoking", func(f *clinical.NewFact) bool {
			return f.FactType == "FACT_SOCIAL_HISTORY" && f.Assertion == "present" && f.Data["value"] == "Never smoker"
		}},
		{"influenza", func(f *clinical.NewFact) bool { return f.Assertion == "absent" && f.TSSource == "document" }},
		{"colonoscopy", func(f *clinical.NewFact) bool { return f.Assertion == "unknown" }},
		{"office visit", func(f *clinical.NewFact) bool {
			return f.FactType == "FACT_ENCOUNTER" && f.Data["encounter_type"] == "ambulatory" && f.Data["reason"] == "Diabetes review" &&
				f.TS.Format("2006-01-02") == "2026-04-30" && f.TSSource == "stated"
		}},
		{"diabetes care plan", func(f *clinical.NewFact) bool {
			a, _ := f.Data["activities"].([]string)
			return f.FactType == "FACT_INSTRUCTION" && len(a) == 2 && a[0] == "HbA1c every 3 months" && a[1] == "Diet counselling" &&
				f.Data["plan_status"] == "active" && len(f.ReviewReasons) == 0
		}},
		{"chest x-ray", func(f *clinical.NewFact) bool {
			return f.FactType == "FACT_IMAGING_REPORT" && f.Assertion == "present" && f.Data["conclusion"] == "No acute findings." &&
				f.TS.Format("2006-01-02") == "2026-04-29"
		}},
		{"breast cancer", func(f *clinical.NewFact) bool {
			return f.FactType == "FACT_FAMILY_HISTORY" && f.Subject == "family" && f.Assertion == "present" &&
				f.Data["relative"] == "mother" && f.Data["onset_age"] == "52 years"
		}},
	}
	for _, c := range cases {
		f := byName(out.Facts, c.name)
		if f == nil || !c.check(f) {
			t.Errorf("%s = %+v", c.name, f)
		}
	}
	if len(out.Facts) != len(cases) || out.RejectedFacts != 0 {
		t.Errorf("facts = %d, rejected %d", len(out.Facts), out.RejectedFacts)
	}
}

func TestMapRefuses(t *testing.T) {
	for _, raw := range []string{`{"resourceType":"Patient"}`, `[]`, `not json`} {
		if _, err := Map([]byte(raw)); err != ErrNotBundle {
			t.Errorf("%s: %v", raw, err)
		}
	}
}
