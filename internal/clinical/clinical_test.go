package clinical

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func loadTestOntology(t *testing.T) *Ontology {
	t.Helper()
	o, err := LoadOntology("../../ontology/tags.json")
	if err != nil {
		t.Fatalf("LoadOntology() error = %v", err)
	}
	return o
}

var jsonBlock = regexp.MustCompile("(?s)```json\\s*\\n(.*?)\\n```")

// exampleExtractions returns every JSON code block with a "facts" array from the prompt examples
func exampleExtractions(t *testing.T) map[string][]byte {
	t.Helper()
	files, err := filepath.Glob("../../prompts/extraction/*.examples.md")
	if err != nil || len(files) == 0 {
		t.Fatalf("no example files: %v", err)
	}
	out := map[string][]byte{}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for i, m := range jsonBlock.FindAllSubmatch(data, -1) {
			if strings.Contains(string(m[1]), `"facts"`) {
				out[filepath.Base(path)+"#"+string(rune('a'+i))] = m[1]
			}
		}
	}
	return out
}

func TestExampleExtractionsParseAndValidate(t *testing.T) {
	o := loadTestOntology(t)
	examples := exampleExtractions(t)
	if len(examples) < 8 {
		t.Fatalf("found only %d example extractions", len(examples))
	}
	received := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)

	for name, raw := range examples {
		t.Run(name, func(t *testing.T) {
			ex, err := ParseExtraction(raw)
			if err != nil {
				t.Fatalf("ParseExtraction() error = %v", err)
			}
			if len(ex.Facts) == 0 {
				t.Fatal("example has no facts")
			}
			out := Prepare(ex, o, PrepareOptions{ReceivedAt: received, PipelineVersion: "test"})
			if out.RejectedFacts != 0 {
				t.Errorf("rejected %d facts: %v", out.RejectedFacts, out.Problems)
			}
			if len(out.RejectedTags) != 0 {
				t.Errorf("rejected tags: %v", out.RejectedTags)
			}
			if out.RejectedLinks != 0 {
				t.Errorf("rejected %d links: %v", out.RejectedLinks, out.Problems)
			}
			for _, f := range ex.Facts {
				if f.ID == "" {
					t.Errorf("fact %q has no id", f.RawName)
				}
			}
			for _, f := range out.Facts {
				if f.Tags[0] != f.FactType && !contains(f.Tags, f.FactType) {
					t.Errorf("fact %q missing its fact_type tag", f.RawName)
				}
				if f.OntologyVersion != o.Version {
					t.Errorf("ontology version = %q", f.OntologyVersion)
				}
			}
			summary := HumanSummary(ex.SourceType, out)
			if strings.ContainsAny(summary, "{}") {
				t.Errorf("summary looks like JSON: %s", summary)
			}
		})
	}
}

func TestParseExtraction_Tolerance(t *testing.T) {
	tests := []struct {
		name      string
		raw       string
		wantFacts int
		wantErr   bool
	}{
		{"plain", `{"source_type":"prescription_image","facts":[{"fact_type":"FACT_MEDICATION","raw_name":"x","tags":[],"confidence":0.9}]}`, 1, false},
		{"code fence", "```json\n{\"facts\":[]}\n```", 0, false},
		{"leading prose and trailing text", "Here you go:\n{\"facts\":[{\"fact_type\":\"FACT_LAB\",\"raw_name\":\"a\",\"tags\":[],\"confidence\":1}]}\nHope this helps {not json}", 1, false},
		{"no object", "sorry, I cannot read this", 0, true},
		{"truncated", `{"facts":[{"fact_type":"FACT_LAB"`, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ex, err := ParseExtraction([]byte(tt.raw))
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseExtraction() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && len(ex.Facts) != tt.wantFacts {
				t.Errorf("facts = %d, want %d", len(ex.Facts), tt.wantFacts)
			}
		})
	}
}

func TestNormalizeSourceType(t *testing.T) {
	for in, want := range map[string]string{
		"prescription_image": SourcePrescriptionImage,
		"lab_report":         SourceLabPDF,
		"LAB_PDF":            SourceLabPDF,
		"something":          SourceUnknown,
	} {
		if got := NormalizeSourceType(in); got != want {
			t.Errorf("NormalizeSourceType(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPrepare_RejectsAndStrips(t *testing.T) {
	o := loadTestOntology(t)
	ex := &Extraction{Facts: []Fact{
		{FactType: "FACT_MEDICATION", RawName: "Metformin 500mg", Assertion: "present", Tags: []string{"MEDCLASS_BIGUANIDE", "MEDCLASS_MADE_UP", "MEDCLASS_BIGUANIDE"}, Confidence: 0.95,
			Data: map[string]interface{}{"rxnorm": "6809", "start_date": "2025-03-01"}},
		{FactType: "FACT_NOT_REAL", RawName: "x", Tags: []string{"FACT_NOT_REAL"}, Confidence: 0.9},
		{FactType: "FACT_LAB", RawName: "", Tags: []string{"FACT_LAB"}, Confidence: 0.9},
		{FactType: "FACT_LAB", RawName: "HbA1c", Tags: []string{"FACT_LAB"}, Confidence: 1.4},
	}}
	received := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	out := Prepare(ex, o, PrepareOptions{ReceivedAt: received})

	if len(out.Facts) != 1 || out.RejectedFacts != 3 {
		t.Fatalf("facts = %d, rejected = %d (%v)", len(out.Facts), out.RejectedFacts, out.Problems)
	}
	f := out.Facts[0]
	if strings.Join(f.Tags, ",") != "FACT_MEDICATION,MEDCLASS_BIGUANIDE,ASSERT_PRESENT" {
		t.Errorf("tags = %v", f.Tags)
	}
	if strings.Join(out.RejectedTags, ",") != "FACT_NOT_REAL,MEDCLASS_MADE_UP" {
		t.Errorf("rejected tags = %v", out.RejectedTags)
	}
	if f.ExternalCodes["rxnorm"] != "6809" {
		t.Errorf("external codes = %v", f.ExternalCodes)
	}
	if !f.TS.Equal(time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("ts = %v, want start_date", f.TS)
	}
}

func TestClinicalTime(t *testing.T) {
	fallback := time.Date(2026, 5, 5, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		data map[string]interface{}
		want time.Time
	}{
		{map[string]interface{}{"collection_date": "2026-01-15T08:30:00Z"}, time.Date(2026, 1, 15, 8, 30, 0, 0, time.UTC)},
		{map[string]interface{}{"onset_date": "03/04/2024"}, time.Date(2024, 3, 4, 0, 0, 0, 0, time.UTC)},
		{map[string]interface{}{"start_date": "yesterday"}, fallback},
		{nil, fallback},
	}
	for _, tt := range tests {
		f := Fact{Data: tt.data}
		got, source := f.ClinicalTime("", fallback)
		if !got.Equal(tt.want) {
			t.Errorf("ClinicalTime(%v) = %v, want %v", tt.data, got, tt.want)
		}
		if want := map[bool]string{true: TSReceived, false: TSStated}[tt.want.Equal(fallback)]; source != want {
			t.Errorf("ClinicalTime(%v) source = %s, want %s", tt.data, source, want)
		}
	}
	// No date of its own: the document date, marked as such
	got, source := (&Fact{}).ClinicalTime("2025-12-30", fallback)
	if !got.Equal(time.Date(2025, 12, 30, 0, 0, 0, 0, time.UTC)) || source != TSDocument {
		t.Errorf("document date = %v %s", got, source)
	}
}

func TestOntology_DescendantsAndSuggest(t *testing.T) {
	o := loadTestOntology(t)
	desc := o.Descendants("MEDCLASS_BETA_LACTAM")
	if !contains(desc, "MEDCLASS_BETA_LACTAM") || !contains(desc, "MEDCLASS_PENICILLIN") || !contains(desc, "MEDCLASS_AMINOPENICILLIN") {
		t.Errorf("Descendants(MEDCLASS_BETA_LACTAM) = %v", desc)
	}
	if o.Descendants("NOT_A_TAG") != nil {
		t.Error("Descendants of unknown tag should be nil")
	}
	if s := o.Suggest("MEDCLASS_PENICILIN", 3); len(s) == 0 {
		t.Error("Suggest() returned nothing for a near miss")
	}
	if !o.IsFactType("FACT_LAB") || o.IsFactType("ORGAN_RENAL") {
		t.Error("IsFactType() wrong")
	}
	if len(o.TagsByAxis("FACT")) != 16 {
		t.Errorf("FACT axis has %d tags", len(o.TagsByAxis("FACT")))
	}
}

func TestParseTagMarkdown(t *testing.T) {
	md := []byte(`# Test Ontology v1.2

## Axis 1: FACT_TYPE

| Tag ID | Display Name | Definition | Examples |
|--------|--------------|------------|----------|
| FACT_MEDICATION | Medication | Drugs | Metformin, Lisinopril |

## Axis 2: ORGAN

| Tag ID | Display Name | Definition | Includes |
|--------|--------------|------------|----------|
| ORGAN_RENAL | Renal | Kidneys | CKD |

### Group

| Tag ID | Display Name | Definition | Examples | Parent Tags |
|--------|--------------|------------|----------|-------------|
| **Sub** |
| MEDCLASS_NSAID | NSAID | Anti-inflammatories | Ibuprofen | — |
| MEDCLASS_COX2 | COX-2 | Selective | Celecoxib | MEDCLASS_NSAID |

## Counts

| Axis | Count |
|------|-------|
| FACT_TYPE | 1 |

`)

	o, err := ParseTagMarkdown(md)
	if err != nil {
		t.Fatalf("ParseTagMarkdown() error = %v", err)
	}
	if o.Version != "1.2" || len(o.Tags) != 4 {
		t.Fatalf("version=%s tags=%d", o.Version, len(o.Tags))
	}
	cox, _ := o.Tag("MEDCLASS_COX2")
	if cox.Axis != "MEDCLASS" || cox.Category != "Sub" || strings.Join(cox.ParentTags, ",") != "MEDCLASS_NSAID" {
		t.Errorf("MEDCLASS_COX2 = %+v", cox)
	}
	med, _ := o.Tag("FACT_MEDICATION")
	if strings.Join(med.Examples, "|") != "Metformin|Lisinopril" {
		t.Errorf("examples = %v", med.Examples)
	}

	bad := []byte("# X v1\n\n| Tag ID | Display Name | Parent Tags |\n|---|---|---|\n| COND_A | A | COND_MISSING |\n")
	if _, err := ParseTagMarkdown(bad); err == nil {
		t.Error("ParseTagMarkdown() should fail on unknown parent tag")
	}
}

func TestHumanSummary(t *testing.T) {
	out := Outcome{Facts: []NewFact{
		{FactType: "FACT_MEDICATION", RawName: "Metformin 500mg BID", Confidence: 0.95,
			Data: map[string]interface{}{"drug_name_raw": "Metformin", "dose_value": 500.0, "dose_unit": "mg", "frequency": "BID"}},
		{FactType: "FACT_MEDICATION", RawName: "Amox", Confidence: 0.6,
			Data: map[string]interface{}{"drug_name_raw": "Amoxicillin", "frequency": "Q8H"}},
	}, RejectedFacts: 0}
	got := HumanSummary(SourcePrescriptionImage, out)
	for _, want := range []string{"2 medications", "Metformin 500 mg twice daily", "Amoxicillin every 8 hours", "1 item was unclear"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary missing %q:\n%s", want, got)
		}
	}

	empty := HumanSummary(SourceLabPDF, Outcome{})
	if !strings.Contains(empty, "this lab report") {
		t.Errorf("empty summary = %q", empty)
	}
	unreadable := HumanSummary(SourcePrescriptionImage, Outcome{RejectedFacts: 2})
	if !strings.Contains(unreadable, "couldn't read") {
		t.Errorf("unreadable summary = %q", unreadable)
	}
}

func TestNormalizeIdentifier(t *testing.T) {
	tests := []struct {
		kind, in, want string
		wantErr        bool
	}{
		{IdentifierPhone, "+1 (555) 123-4567", "+15551234567", false},
		{IdentifierPhone, "15551234567", "+15551234567", false},       // channel IDs carry the country code
		{IdentifierPhone, "0091 98123 45678", "+919812345678", false}, // 00 international prefix
		{IdentifierPhone, "12345", "", true},                          // too short to be international
		{IdentifierPhone, "+44 20 7946 0958 ext 2", "", true},
		{IdentifierPhone, "+0123456789", "", true}, // no country code starts with 0
		{IdentifierEmail, " A@B.com ", "a@b.com", false},
		{IdentifierMRN, "MRN-1", "MRN-1", false},
		{IdentifierPhone, "+", "", true},
		{"fax", "1", "", true},
	}
	for _, tt := range tests {
		got, err := NormalizeIdentifier(tt.kind, tt.in)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("NormalizeIdentifier(%s, %q) = %q, %v", tt.kind, tt.in, got, err)
		}
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func TestPrepare_Links(t *testing.T) {
	o := loadTestOntology(t)
	ex := &Extraction{Facts: []Fact{
		{ID: "acn_med_001", FactType: "FACT_MEDICATION", RawName: "Metformin", Assertion: "present", Tags: []string{"MEDCLASS_BIGUANIDE"}, Confidence: 0.9,
			Links: []FactLink{
				{Target: "acn_cond_001", Relationship: "indicated_for", Rationale: "diabetes"},
				{Target: "acn_cond_001", Relationship: "indicated_for"},            // duplicate
				{Target: "rec_1", Relationship: "caution_due_to", Confidence: 0.8}, // existing record
				{Target: "acn_lab_001", Relationship: "indicated_for"},             // MED -> LAB not allowed
				{Target: "acn_missing", Relationship: "indicated_for"},             // unknown target
				{Target: "acn_cond_001", Relationship: "made_up_relation"},         // unknown type
				{Target: "acn_med_001", Relationship: "replaces"},                  // self
			}},
		{ID: "acn_cond_001", FactType: "FACT_CONDITION", RawName: "Type 2 diabetes", Assertion: "present", Tags: []string{"COND_DIABETES_TYPE2"}, Confidence: 0.95},
		{ID: "acn_lab_001", FactType: "FACT_LAB", RawName: "HbA1c 8.1", Tags: []string{"LAB_GLUCOSE_A1C"}, Confidence: 0.97,
			Links: []FactLink{
				{Target: "acn_cond_001", Relationship: "evidence_for"}, // inverse of manifested_by: flips
				{Target: "rec_1", Relationship: "evidence_for"},        // rec_1 is a lab: LAB -> LAB not allowed
			}},
		{ID: "acn_x", FactType: "FACT_NOPE", RawName: "bad", Confidence: 0.9,
			Links: []FactLink{{Target: "acn_cond_001", Relationship: "caused_by"}}}, // source rejected
	}}
	refs := map[string]ExistingRef{"rec_1": {FactID: "stored-egfr", FactType: "FACT_LAB"}}
	out := Prepare(ex, o, PrepareOptions{ReceivedAt: time.Now(), ExistingRefs: refs})

	if out.LinksExtracted != 10 {
		t.Errorf("links extracted = %d", out.LinksExtracted)
	}
	if len(out.Links) != 3 || out.RejectedLinks != 6 {
		t.Fatalf("links = %+v rejected = %d problems = %v", out.Links, out.RejectedLinks, out.Problems)
	}
	ind, caution, manifested := out.Links[0], out.Links[1], out.Links[2]
	if ind.Type != "indicated_for" || ind.SourceIndex != 0 || ind.TargetIndex != 1 || ind.Rationale != "diabetes" || ind.Confidence != 0.9 {
		t.Errorf("indicated_for = %+v", ind)
	}
	if caution.Type != "caution_due_to" || caution.TargetIndex != -1 || caution.TargetFactID != "stored-egfr" || caution.Confidence != 0.8 {
		t.Errorf("caution_due_to = %+v", caution)
	}
	if manifested.Type != "manifested_by" || manifested.SourceIndex != 1 || manifested.TargetIndex != 2 {
		t.Errorf("flipped evidence_for = %+v", manifested)
	}
	if strings.Join(out.RejectedLinkTypes, ",") != "made_up_relation" {
		t.Errorf("rejected link types = %v", out.RejectedLinkTypes)
	}
	if out.Facts[0].LocalID != "acn_med_001" {
		t.Errorf("local id = %q", out.Facts[0].LocalID)
	}
}

func TestPrepare_InverseLinkToExistingRecord(t *testing.T) {
	o := loadTestOntology(t)
	ex := &Extraction{Facts: []Fact{
		{ID: "acn_lab_001", FactType: "FACT_LAB", RawName: "eGFR 30", Tags: []string{"LAB_RENAL_FUNCTION"}, Confidence: 0.97,
			Links: []FactLink{{Target: "rec_2", Relationship: "evidence_for"}}},
	}}
	refs := map[string]ExistingRef{"rec_2": {FactID: "stored-ckd", FactType: "FACT_CONDITION"}}
	out := Prepare(ex, o, PrepareOptions{ExistingRefs: refs})
	if len(out.Links) != 1 {
		t.Fatalf("links = %+v problems = %v", out.Links, out.Problems)
	}
	l := out.Links[0]
	if l.Type != "manifested_by" || l.SourceIndex != -1 || l.SourceFactID != "stored-ckd" || l.TargetIndex != 0 {
		t.Errorf("link = %+v", l)
	}
}

func TestLinkTypesLoaded(t *testing.T) {
	o := loadTestOntology(t)
	lt, ok := o.LinkType("caution_due_to")
	if !ok || !lt.Allows("FACT_MEDICATION", "FACT_LAB") || lt.Allows("FACT_LAB", "FACT_MEDICATION") {
		t.Errorf("caution_due_to = %+v", lt)
	}
	occurred, _ := o.LinkType("occurred_during")
	if !occurred.Allows("FACT_VITAL", "FACT_ENCOUNTER") || occurred.Allows("FACT_VITAL", "FACT_LAB") {
		t.Error("wildcard source handling wrong")
	}
}
