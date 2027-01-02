package export

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/no-emr/platform/internal/clinical"
)

// FHIR is a FHIR R4 view of a record (design §3.6, "Other formats"). It is
// not the archive: it carries current facts the format can hold, as the
// sources worded them, and leaves the rest out, counted.

// FactReader reads a record's facts (implemented by clinical.PostgresFactStore)
type FactReader interface {
	QueryFacts(ctx context.Context, q clinical.FactQuery) ([]clinical.StoredFact, int, error)
}

// FHIRBundle is the view and what it could not carry
type FHIRBundle struct {
	Bundle map[string]interface{}
	// NotCarried counts current facts left out, by fact type: types FHIR
	// resources here do not hold, and negatives without a named item
	NotCarried map[string]int
}

// fhirTypes are the fact types the view carries
var fhirTypes = []string{"FACT_CONDITION", "FACT_ALLERGY", "FACT_MEDICATION", "FACT_LAB", "FACT_VITAL", "FACT_IMMUNIZATION", "FACT_PROCEDURE",
	"FACT_ENCOUNTER", "FACT_INSTRUCTION", "FACT_IMAGING_REPORT", "FACT_FAMILY_HISTORY"}

// codeSystems are the FHIR system URIs for codes a source gave. Codes from
// tag mappings are never added: none is verified (ENVELOPE.md §4).
var codeSystems = map[string]string{
	"atc":    "http://www.whocc.no/atc",
	"icd10":  "http://hl7.org/fhir/sid/icd-10",
	"icd11":  "http://id.who.int/icd/release/11/mms",
	"loinc":  "http://loinc.org",
	"snomed": "http://snomed.info/sct",
	"rxnorm": "http://www.nlm.nih.gov/research/umls/rxnorm",
	"cvx":    "http://hl7.org/fhir/sid/cvx",
	"cpt":    "http://www.ama-assn.org/go/cpt",
	"ndc":    "http://hl7.org/fhir/sid/ndc",
}

const pageSize = 500

// BuildFHIR reads the record's current facts and returns them as a FHIR R4
// collection Bundle. Facts a person rejected are already out of the views.
func BuildFHIR(ctx context.Context, facts FactReader, tenantID, patientID string, now time.Time) (*FHIRBundle, error) {
	out := &FHIRBundle{NotCarried: map[string]int{}}
	patientRef := "urn:uuid:" + patientID
	entries := []interface{}{entry(patientRef, map[string]interface{}{"resourceType": "Patient", "id": patientID})}

	// Count what is left out: every current fact of a type the view does not carry
	carried := map[string]bool{}
	for _, t := range fhirTypes {
		carried[t] = true
	}
	var rows []clinical.StoredFact
	for offset := 0; ; offset += pageSize {
		page, total, err := facts.QueryFacts(ctx, clinical.FactQuery{TenantID: tenantID, PatientID: patientID,
			IncludeNegated: true, OrderBy: "ts ASC", Limit: pageSize, Offset: offset})
		if err != nil {
			return nil, fmt.Errorf("read facts: %w", err)
		}
		rows = append(rows, page...)
		if len(page) < pageSize || offset+len(page) >= total {
			break
		}
	}
	for _, f := range rows {
		family := f.Subject == clinical.SubjectFamily
		if !carried[f.FactType] || (f.Subject != "" && f.Subject != clinical.SubjectPatient && !family) {
			out.NotCarried[f.FactType]++
			continue
		}
		if family {
			// About a relative, whatever its type: FamilyMemberHistory or nothing
			f.FactType = "FACT_FAMILY_HISTORY"
		}
		res := resource(f, patientRef)
		if res == nil {
			out.NotCarried[f.FactType]++
			continue
		}
		entries = append(entries, entry("urn:uuid:"+f.FactID, res))
	}
	out.Bundle = map[string]interface{}{
		"resourceType": "Bundle",
		"type":         "collection",
		"timestamp":    now.UTC().Truncate(time.Second).Format(time.RFC3339),
		"entry":        entries,
	}
	return out, nil
}

func entry(fullURL string, res map[string]interface{}) map[string]interface{} {
	return map[string]interface{}{"fullUrl": fullURL, "resource": res}
}

// resource maps one fact, or returns nil when FHIR cannot say it as the source did
func resource(f clinical.StoredFact, patientRef string) map[string]interface{} {
	subject := map[string]interface{}{"reference": patientRef}
	r := map[string]interface{}{"id": f.FactID}
	if n := note(f); n != nil {
		r["note"] = n
	}
	date, dated := factDate(f)
	switch f.FactType {
	case "FACT_CONDITION":
		r["resourceType"] = "Condition"
		r["subject"] = subject
		r["code"] = concept(f.RawName, f.ExternalCodes)
		if s := map[string]string{"active": "active", "resolved": "resolved", "remission": "remission"}[f.Status]; s != "" {
			r["clinicalStatus"] = coded("http://terminology.hl7.org/CodeSystem/condition-clinical", s)
		}
		if v := verification(f.Assertion); v != "" {
			r["verificationStatus"] = coded("http://terminology.hl7.org/CodeSystem/condition-ver-status", v)
		}
		if dated {
			r["recordedDate"] = date
		}
	case "FACT_ALLERGY":
		name := field(f.Data, "allergen")
		if name == "" {
			if f.Assertion == "absent" {
				// "No known allergies" needs a coded concept in FHIR; the
				// wording alone would read as an allergy refuted by name
				return nil
			}
			name = f.RawName
		}
		r["resourceType"] = "AllergyIntolerance"
		r["patient"] = subject
		r["code"] = concept(name, f.ExternalCodes)
		// clinicalStatus must be present unless entered in error (ait-1),
		// from a required value set with no "unknown": an allergy the source
		// states without saying it resolved is active
		status := "active"
		if f.Status == "resolved" {
			status = "resolved"
		}
		r["clinicalStatus"] = coded("http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical", status)
		if v := verification(f.Assertion); v != "" {
			r["verificationStatus"] = coded("http://terminology.hl7.org/CodeSystem/allergyintolerance-verification", v)
		}
		if reaction := field(f.Data, "reaction"); reaction != "" && reaction != "unknown" && f.Assertion != "absent" {
			r["reaction"] = []interface{}{map[string]interface{}{"manifestation": []interface{}{map[string]interface{}{"text": reaction}}}}
		}
		if dated {
			r["recordedDate"] = date
		}
	case "FACT_MEDICATION":
		r["resourceType"] = "MedicationStatement"
		r["subject"] = subject
		r["medicationCodeableConcept"] = concept(f.RawName, f.ExternalCodes)
		status := map[string]string{"active": "active", "stopped": "stopped", "on_hold": "on-hold", "completed": "completed"}[f.Status]
		switch {
		case f.Assertion == "absent":
			status = "not-taken"
		case status == "" || f.Assertion != "present":
			status = "unknown"
		}
		r["status"] = status
		if d := dosage(f.Data); d != nil {
			r["dosage"] = []interface{}{d}
		}
		if dated {
			r["dateAsserted"] = date
		}
	case "FACT_LAB", "FACT_VITAL":
		r["resourceType"] = "Observation"
		// NoEMR does not know whether the source's result was final
		r["status"] = "unknown"
		r["subject"] = subject
		r["code"] = concept(f.RawName, f.ExternalCodes)
		if f.FactType == "FACT_LAB" {
			r["category"] = []interface{}{coded("http://terminology.hl7.org/CodeSystem/observation-category", "laboratory")}
		}
		switch {
		case f.Quantity != nil && f.Quantity.Value != nil:
			q := map[string]interface{}{"value": *f.Quantity.Value}
			if f.Quantity.Unit != "" {
				q["unit"] = f.Quantity.Unit
			}
			r["valueQuantity"] = q
		case field(f.Data, "value") != "":
			r["valueString"] = field(f.Data, "value")
		default:
			r["dataAbsentReason"] = coded("http://terminology.hl7.org/CodeSystem/data-absent-reason", "unknown")
		}
		if dated {
			r["effectiveDateTime"] = date
		}
	case "FACT_IMMUNIZATION":
		r["resourceType"] = "Immunization"
		r["patient"] = subject
		r["vaccineCode"] = concept(f.RawName, f.ExternalCodes)
		switch f.Assertion {
		case "present":
			r["status"] = "completed"
		case "absent":
			r["status"] = "not-done"
		default:
			return nil
		}
		if dated {
			r["occurrenceDateTime"] = date
		} else {
			r["occurrenceString"] = "date not recorded"
		}
	case "FACT_PROCEDURE":
		r["resourceType"] = "Procedure"
		r["subject"] = subject
		r["code"] = concept(f.RawName, f.ExternalCodes)
		r["status"] = "unknown"
		if f.Assertion == "absent" {
			r["status"] = "not-done"
		}
		if dated {
			r["performedDateTime"] = date
		}
	case "FACT_ENCOUNTER":
		r["resourceType"] = "Encounter"
		r["subject"] = subject
		r["status"] = encounterStatus(field(f.Data, "encounter_status"), f.Assertion)
		r["class"] = encounterClass(field(f.Data, "encounter_type"))
		types := []interface{}{concept(f.RawName, f.ExternalCodes)}
		if stated := field(f.Data, "encounter_type"); stated != "" && r["class"].(map[string]interface{})["code"] == "UNK" {
			types = append(types, map[string]interface{}{"text": stated}) // the wording a class could not carry
		}
		r["type"] = types
		if reason := field(f.Data, "reason"); reason != "" {
			r["reasonCode"] = []interface{}{map[string]interface{}{"text": reason}}
		}
		start := firstField(f.Data, "encounter_date", "date")
		if start == "" && dated {
			start = date
		}
		if p := period(start, field(f.Data, "end_date")); p != nil {
			r["period"] = p
		}
	case "FACT_INSTRUCTION":
		if f.Assertion == "absent" {
			return nil // an instruction not to do something needs a coded activity
		}
		r["resourceType"] = "CarePlan"
		r["subject"] = subject
		r["status"] = oneOf(field(f.Data, "plan_status"), "unknown", "draft", "active", "on-hold", "revoked", "completed")
		r["intent"] = oneOf(field(f.Data, "intent"), "plan", "proposal", "order", "option")
		r["title"] = f.RawName
		if d := field(f.Data, "description"); d != "" {
			r["description"] = d
		}
		var acts []interface{}
		for _, a := range stringList(f.Data["activities"]) {
			acts = append(acts, map[string]interface{}{"detail": map[string]interface{}{"description": a, "status": "unknown"}})
		}
		if len(acts) > 0 {
			r["activity"] = acts
		}
		if p := period(field(f.Data, "start_date"), field(f.Data, "end_date")); p != nil {
			r["period"] = p
		}
		if dated {
			r["created"] = date
		}
	case "FACT_IMAGING_REPORT":
		r["resourceType"] = "DiagnosticReport"
		r["subject"] = subject
		r["category"] = []interface{}{coded("http://terminology.hl7.org/CodeSystem/v2-0074", "RAD")}
		r["code"] = concept(f.RawName, f.ExternalCodes)
		status := oneOf(field(f.Data, "report_status"), "unknown", "registered", "partial", "preliminary", "final", "amended", "corrected", "appended", "cancelled")
		if f.Assertion == "absent" {
			status = "cancelled"
		}
		r["status"] = status
		if c := field(f.Data, "conclusion"); c != "" {
			r["conclusion"] = c
		}
		if findings := field(f.Data, "findings"); findings != "" {
			r["conclusionCode"] = []interface{}{map[string]interface{}{"text": findings}}
		}
		when := field(f.Data, "date")
		if when == "" && dated {
			when = date
		}
		if when != "" {
			r["effectiveDateTime"] = when
		}
	case "FACT_FAMILY_HISTORY":
		if f.Assertion == "absent" || f.Assertion == "unknown" {
			return nil // "no family history of X" needs a coded concept in FHIR
		}
		relative := firstField(f.Data, "relative", "family_member")
		name := firstField(f.Data, "condition")
		if name == "" {
			name = f.RawName
		}
		r["resourceType"] = "FamilyMemberHistory"
		r["patient"] = subject
		r["status"] = "partial"
		if relative == "" {
			relative = "relative not recorded"
		}
		r["relationship"] = map[string]interface{}{"text": relative}
		c := map[string]interface{}{"code": concept(name, f.ExternalCodes)}
		if onset := firstField(f.Data, "onset_age", "age_at_diagnosis", "onset"); onset != "" {
			c["onsetString"] = onset
		}
		if outcome := field(f.Data, "outcome"); outcome != "" {
			c["outcome"] = map[string]interface{}{"text": outcome}
		}
		if died, ok := f.Data["contributed_to_death"].(bool); ok {
			c["contributedToDeath"] = died
		}
		r["condition"] = []interface{}{c}
		if when := field(f.Data, "date"); when != "" {
			r["date"] = when
		} else if dated {
			r["date"] = date
		}
	default:
		return nil
	}
	return r
}

// encounterStatus maps a stated visit status; a visit a document reports
// without one is unknown, not finished
func encounterStatus(stated, assertion string) string {
	if assertion == "absent" {
		return "cancelled"
	}
	return oneOf(stated, "unknown", "planned", "arrived", "triaged", "in-progress", "onleave", "finished", "cancelled")
}

// actCodes are HL7 v3 ActEncounterCode values for visit types as sources word them
var actCodes = map[string][2]string{
	"ambulatory": {"AMB", "ambulatory"}, "office_visit": {"AMB", "ambulatory"}, "outpatient": {"AMB", "ambulatory"}, "clinic": {"AMB", "ambulatory"},
	"emergency": {"EMER", "emergency"}, "inpatient": {"IMP", "inpatient encounter"}, "admission": {"IMP", "inpatient encounter"},
	"virtual": {"VR", "virtual"}, "telehealth": {"VR", "virtual"}, "teleconsultation": {"VR", "virtual"},
	"home": {"HH", "home health"}, "home_visit": {"HH", "home health"},
}

// encounterClass is the visit's class: a v3 code when the wording names
// one, otherwise unknown (the wording is kept in Encounter.type)
func encounterClass(stated string) map[string]interface{} {
	key := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(stated), " ", "_"))
	if c, ok := actCodes[key]; ok {
		return map[string]interface{}{"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode", "code": c[0], "display": c[1]}
	}
	return map[string]interface{}{"system": "http://terminology.hl7.org/CodeSystem/v3-NullFlavor", "code": "UNK", "display": "unknown"}
}

// period is a FHIR Period from dates as written; nil when neither is a date
func period(start, end string) map[string]interface{} {
	p := map[string]interface{}{}
	if isDate(start) {
		p["start"] = start
	}
	if isDate(end) {
		p["end"] = end
	}
	if len(p) == 0 {
		return nil
	}
	return p
}

// isDate accepts the FHIR date forms: YYYY, YYYY-MM, YYYY-MM-DD, or a dateTime
func isDate(s string) bool {
	for _, layout := range []string{"2006", "2006-01", "2006-01-02", time.RFC3339} {
		if _, err := time.Parse(layout, s); err == nil {
			return true
		}
	}
	return false
}

// oneOf returns v when it is one of allowed, else fallback
func oneOf(v, fallback string, allowed ...string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	return fallback
}

func firstField(data map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if v := field(data, k); v != "" {
			return v
		}
	}
	return ""
}

// stringList reads a list of strings from data
func stringList(v interface{}) []string {
	var out []string
	switch l := v.(type) {
	case []interface{}:
		for _, x := range l {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
	case []string:
		for _, s := range l {
			if strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
	}
	return out
}

// verification is the FHIR verification status for a polarity; present
// says the source stated it, not that anyone confirmed it, so it maps to none
func verification(assertion string) string {
	switch assertion {
	case "absent":
		return "refuted"
	case "possible":
		return "provisional"
	case "unknown":
		return "unconfirmed"
	}
	return ""
}

// factDate is the fact's date when the source gave one; a received time is not a clinical date
func factDate(f clinical.StoredFact) (string, bool) {
	if f.TS.IsZero() || f.TSSource == "received" {
		return "", false
	}
	return f.TS.UTC().Format("2006-01-02"), true
}

// concept is the source wording, with the codes the source itself gave
func concept(wording string, codes map[string]string) map[string]interface{} {
	c := map[string]interface{}{"text": wording}
	var systems []string
	for k := range codes {
		if codeSystems[k] != "" && codes[k] != "" {
			systems = append(systems, k)
		}
	}
	sort.Strings(systems)
	var codings []interface{}
	for _, k := range systems {
		codings = append(codings, map[string]interface{}{"system": codeSystems[k], "code": codes[k]})
	}
	if len(codings) > 0 {
		c["coding"] = codings
	}
	return c
}

func coded(system, code string) map[string]interface{} {
	return map[string]interface{}{"coding": []interface{}{map[string]interface{}{"system": system, "code": code}}}
}

// note marks a fact a safety check flagged and nobody has confirmed
func note(f clinical.StoredFact) []interface{} {
	if !f.NeedsReview || f.Review == "confirmed" {
		return nil
	}
	msg := "Needs review: not confirmed by a person"
	if len(f.ReviewReasons) > 0 {
		msg += " (" + strings.Join(f.ReviewReasons, ", ") + ")"
	}
	return []interface{}{map[string]interface{}{"text": msg}}
}

// dosage copies the dose as written: text, and a quantity only when both value and unit were given
func dosage(data map[string]interface{}) map[string]interface{} {
	var parts []string
	for _, k := range []string{"dose_text", "frequency", "route", "duration"} {
		if v := field(data, k); v != "" {
			parts = append(parts, v)
		}
	}
	d := map[string]interface{}{}
	value, hasValue := number(data["dose_value"])
	unit := field(data, "dose_unit")
	if hasValue && unit != "" {
		d["doseAndRate"] = []interface{}{map[string]interface{}{"doseQuantity": map[string]interface{}{"value": value, "unit": unit}}}
		if field(data, "dose_text") == "" {
			parts = append([]string{strconv.FormatFloat(value, 'f', -1, 64) + " " + unit}, parts...)
		}
	}
	if len(parts) > 0 {
		d["text"] = strings.Join(parts, ", ")
	}
	if len(d) == 0 {
		return nil
	}
	return d
}

func field(data map[string]interface{}, key string) string {
	switch v := data[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func number(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	}
	return 0, false
}
