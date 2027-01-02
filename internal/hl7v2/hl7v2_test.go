package hl7v2

import (
	"os"
	"strings"
	"testing"

	"github.com/no-emr/platform/internal/clinical"
)

// testdata/oru.hl7 is a made-up message: the patient, codes and values are
// invented for the test
func TestMap(t *testing.T) {
	raw, err := os.ReadFile("testdata/oru.hl7")
	if err != nil {
		t.Fatal(err)
	}
	m, err := Map(raw)
	if err != nil {
		t.Fatal(err)
	}
	ex := m.Extraction
	if ex.SourceType != clinical.SourceHL7v2 || ex.DocumentDate != "2026-03-12" || m.MessageType != "ORU^R01" {
		t.Errorf("source %q date %q type %q", ex.SourceType, ex.DocumentDate, m.MessageType)
	}
	if ex.DocumentPatientName != "Alex J Sample" {
		t.Errorf("patient name = %q", ex.DocumentPatientName)
	}
	byName := map[string]clinical.Fact{}
	for _, f := range ex.Facts {
		byName[f.RawName] = f
		if f.Confidence != 1 || len(f.Tags) != 1 || f.Tags[0] != f.FactType || !strings.HasPrefix(f.ID, "hl7_") {
			t.Errorf("%s: confidence %v tags %v id %q", f.RawName, f.Confidence, f.Tags, f.ID)
		}
	}

	hb := byName["Hemoglobin [Mass/volume] in Blood"]
	want := map[string]interface{}{"test_name": "Hemoglobin [Mass/volume] in Blood", "value": 11.2, "unit": "g/dL",
		"reference_range": "12.0-15.5", "interpretation": "low", "collection_date": "2026-03-11", "loinc": "718-7",
		"panel": "CBC W Auto Differential panel - Blood"}
	for k, v := range want {
		if hb.Data[k] != v {
			t.Errorf("hemoglobin %s = %v, want %v", k, hb.Data[k], v)
		}
	}
	if hb.FactType != "FACT_LAB" {
		t.Errorf("hemoglobin type %s", hb.FactType)
	}
	if got := byName["Leukocytes [#/volume] in Blood"].Data["unit"]; got != "10*3/uL" {
		t.Errorf("unit without a text = %v", got)
	}
	if got := byName["Color of Urine"].Data["value_text"]; got != "Pale & yellow" {
		t.Errorf("escaped text = %q", got)
	}
	cr := byName["Creatinine"]
	if cr.Data["value_text"] != "<0.5" || cr.Data["result_status"] != "preliminary" {
		t.Errorf("structured numeric = %v", cr.Data)
	}
	if got := byName["SARS-CoV-2 RNA"].Data["value_text"]; got != "Not detected" {
		t.Errorf("coded value = %v", got)
	}
	if _, ok := byName["Glucose"]; ok {
		t.Error("a result marked wrong was read")
	}

	pen := byName["Penicillin"]
	if pen.FactType != "FACT_ALLERGY" || pen.Status != "active" || pen.Data["severity"] != "severe" ||
		pen.Data["reaction"] != "Hives, Wheezing" || pen.Data["date"] != "2019-05-04" || pen.Data["rxnorm"] != "70618" {
		t.Errorf("penicillin = %+v", pen)
	}
	if byName["Peanut"].Data["severity"] != "mild" {
		t.Errorf("peanut = %+v", byName["Peanut"])
	}

	dm := byName["Type 2 diabetes mellitus without complications"]
	if _, dated := dm.Data["date"]; dm.FactType != "FACT_CONDITION" || dm.Assertion != "present" || dm.Data["icd10"] != "E11.9" || dated {
		t.Errorf("diabetes = %+v", dm)
	}
	if a := byName["Suspected anemia"]; a.Assertion != "possible" || a.Data["date"] != "2026-03-11" {
		t.Errorf("working diagnosis = %+v", a)
	}

	covid := byName["COVID-19, mRNA, LNP-S, PF, 30 mcg/0.3 mL dose"]
	if covid.FactType != "FACT_IMMUNIZATION" || covid.Assertion != "present" || covid.Data["cvx"] != "208" || covid.Data["date_administered"] != "2025-01-10" {
		t.Errorf("covid = %+v", covid)
	}
	if byName["Influenza, seasonal, injectable"].Assertion != "absent" {
		t.Error("a refused vaccine is not absent")
	}
	if _, ok := byName["MMR"]; ok {
		t.Error("a deleted vaccine was read")
	}

	// 5 results, 2 allergies, 2 diagnoses, 2 vaccines
	if len(ex.Facts) != 11 {
		t.Errorf("%d facts, want 11", len(ex.Facts))
	}
	if m.Withdrawn != 2 || m.NotMapped["ZZZ"] != 1 || m.NotMapped["OBX"] != 1 || m.NotMapped["NTE"] != 0 {
		t.Errorf("withdrawn %d not mapped %v", m.Withdrawn, m.NotMapped)
	}
	if !strings.Contains(ex.Notes, "ORU^R01") || strings.Contains(ex.Notes, "Sample") || strings.Contains(ex.Notes, "hemolysed") {
		t.Errorf("notes = %q", ex.Notes)
	}
}

func TestMapRejectsOtherInput(t *testing.T) {
	for _, in := range []string{"", "hello", "MSHX|", `{"resourceType":"Bundle"}`, "PID|1||x\r"} {
		if _, err := Map([]byte(in)); err != ErrNotHL7 {
			t.Errorf("Map(%q) = %v", in, err)
		}
	}
}

func TestOtherDelimitersAndLineEndings(t *testing.T) {
	msg := "MSH#*@!%#A#B#C#D#20260101##ADT*A08#1#P#2.3\nPID#1##1##Doe*Sam\r\nAL1#1#DA#*Sulfa drugs#MO#Rash@Itch\n"
	m, err := Map([]byte(msg))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Extraction.Facts) != 1 || m.Extraction.Facts[0].RawName != "Sulfa drugs" || m.Extraction.Facts[0].Data["reaction"] != "Rash, Itch" {
		t.Fatalf("facts = %+v", m.Extraction.Facts)
	}
	if m.Extraction.DocumentPatientName != "Sam Doe" || m.MessageType != "ADT^A08" {
		t.Errorf("name %q type %q", m.Extraction.DocumentPatientName, m.MessageType)
	}
}

func TestDay(t *testing.T) {
	for in, want := range map[string]string{"20260115": "2026-01-15", "202601151030-0500": "2026-01-15", "2026": "", "202601": "", "2026011x": "", "": ""} {
		if got := day(in); got != want {
			t.Errorf("day(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUnescape(t *testing.T) {
	e := encoding{field: '|', component: '^', repetition: '~', escape: '\\', subcomponent: '&'}
	if got := e.unescape(`a\F\b\S\c\R\d\E\e\.br\f\X41\\H\g`); got != "a|b^c~d\\e\nfAg" {
		t.Errorf("unescape = %q", got)
	}
}
