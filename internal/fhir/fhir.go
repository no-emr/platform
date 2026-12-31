// Package fhir maps a FHIR R4 Bundle to facts in code, without a model
// (design §4.3). Each fact keeps the source's own wording, status, dates,
// doses and codes; a model may then add tags, and nothing else.
package fhir

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/no-emr/platform/internal/clinical"
)

// ErrNotBundle is returned for JSON that is not a FHIR Bundle
var ErrNotBundle = errors.New("not a FHIR R4 Bundle")

// MaxEntries bounds the resources read from one bundle
const MaxEntries = 5000

// Mapped is a bundle read into facts
type Mapped struct {
	Extraction *clinical.Extraction
	// NotMapped counts resources by type that no fact type holds here
	NotMapped map[string]int
	// EnteredInError counts resources the source marked as entered in error
	EnteredInError int
}

type concept struct {
	Text   string   `json:"text"`
	Coding []coding `json:"coding"`
}

type coding struct {
	System  string `json:"system"`
	Code    string `json:"code"`
	Display string `json:"display"`
}

type quantity struct {
	Value *json.Number `json:"value"`
	Unit  string       `json:"unit"`
	Code  string       `json:"code"`
}

type reference struct {
	Reference string `json:"reference"`
}

type period struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type annotation struct {
	Text string `json:"text"`
}

// resource holds the fields this mapping reads, across resource types.
// Fields whose shape differs between types are read per type from Raw.
type resource struct {
	ResourceType       string   `json:"resourceType"`
	ID                 string   `json:"id"`
	Status             string   `json:"status"`
	ClinicalStatus     *concept `json:"clinicalStatus"`
	VerificationStatus *concept `json:"verificationStatus"`
	Code               *concept `json:"code"`
	Name               []struct {
		Use    string   `json:"use"`
		Text   string   `json:"text"`
		Family string   `json:"family"`
		Given  []string `json:"given"`
	} `json:"name"`

	// Conditions
	OnsetDateTime string `json:"onsetDateTime"`
	RecordedDate  string `json:"recordedDate"`

	// Allergies
	Reaction []struct {
		Manifestation []concept `json:"manifestation"`
		Severity      string    `json:"severity"`
	} `json:"reaction"`

	// Medications
	MedicationCodeableConcept *concept   `json:"medicationCodeableConcept"`
	MedicationReference       *reference `json:"medicationReference"`
	AuthoredOn                string     `json:"authoredOn"`
	EffectiveDateTime         string     `json:"effectiveDateTime"`
	EffectivePeriod           *period    `json:"effectivePeriod"`
	DosageInstruction         []dosage   `json:"dosageInstruction"`
	Dosage                    []dosage   `json:"dosage"`

	// Observations
	Category       json.RawMessage `json:"category"`
	ValueQuantity  *quantity       `json:"valueQuantity"`
	ValueString    *string         `json:"valueString"`
	ValueConcept   *concept        `json:"valueCodeableConcept"`
	Component      []component     `json:"component"`
	EffectiveInst  string          `json:"effectiveInstant"`
	ReferenceRange []struct {
		Text string `json:"text"`
	} `json:"referenceRange"`

	// Immunizations
	VaccineCode        *concept `json:"vaccineCode"`
	OccurrenceDateTime string   `json:"occurrenceDateTime"`

	// Procedures
	PerformedDateTime string  `json:"performedDateTime"`
	PerformedPeriod   *period `json:"performedPeriod"`

	// Encounters and care plans
	Class       *coding   `json:"class"`
	Type        []concept `json:"type"`
	ServiceType *concept  `json:"serviceType"`
	ReasonCode  []concept `json:"reasonCode"`
	Period      *period   `json:"period"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Intent      string    `json:"intent"`
	Activity    []struct {
		Detail *struct {
			Code        *concept `json:"code"`
			Description string   `json:"description"`
			Status      string   `json:"status"`
		} `json:"detail"`
	} `json:"activity"`

	// Diagnostic reports
	Conclusion     string      `json:"conclusion"`
	ConclusionCode []concept   `json:"conclusionCode"`
	Result         []reference `json:"result"`
	Issued         string      `json:"issued"`

	// Family history
	Date         string   `json:"date"`
	Relationship *concept `json:"relationship"`
	Condition    []struct {
		Code               *concept  `json:"code"`
		Outcome            *concept  `json:"outcome"`
		ContributedToDeath *bool     `json:"contributedToDeath"`
		OnsetAge           *quantity `json:"onsetAge"`
		OnsetString        string    `json:"onsetString"`
	} `json:"condition"`

	Note []annotation `json:"note"`
}

type dosage struct {
	Text   string   `json:"text"`
	Route  *concept `json:"route"`
	Timing *struct {
		Code   *concept `json:"code"`
		Repeat *struct {
			Frequency  *json.Number `json:"frequency"`
			Period     *json.Number `json:"period"`
			PeriodUnit string       `json:"periodUnit"`
		} `json:"repeat"`
	} `json:"timing"`
	DoseAndRate []struct {
		DoseQuantity *quantity `json:"doseQuantity"`
	} `json:"doseAndRate"`
}

type component struct {
	Code          *concept  `json:"code"`
	ValueQuantity *quantity `json:"valueQuantity"`
	ValueString   *string   `json:"valueString"`
}

type bundle struct {
	ResourceType string `json:"resourceType"`
	Timestamp    string `json:"timestamp"`
	Meta         *struct {
		LastUpdated string `json:"lastUpdated"`
	} `json:"meta"`
	Entry []struct {
		FullURL  string          `json:"fullUrl"`
		Resource json.RawMessage `json:"resource"`
	} `json:"entry"`
}

// codeKeys are the data fields external codes are kept in, by FHIR system
var codeKeys = map[string]string{
	"http://www.whocc.no/atc":                     "atc",
	"http://hl7.org/fhir/sid/icd-10":              "icd10",
	"http://hl7.org/fhir/sid/icd-10-cm":           "icd10",
	"http://id.who.int/icd/release/11/mms":        "icd11",
	"http://loinc.org":                            "loinc",
	"http://snomed.info/sct":                      "snomed",
	"http://www.nlm.nih.gov/research/umls/rxnorm": "rxnorm",
	"http://hl7.org/fhir/sid/cvx":                 "cvx",
	"http://www.ama-assn.org/go/cpt":              "cpt",
	"http://hl7.org/fhir/sid/ndc":                 "ndc",
}

// Map reads a FHIR R4 Bundle. The patient's name goes only to
// DocumentPatientName, for the wrong-person check.
func Map(raw []byte) (*Mapped, error) {
	var b bundle
	if err := json.Unmarshal(raw, &b); err != nil || b.ResourceType != "Bundle" {
		return nil, ErrNotBundle
	}
	if len(b.Entry) > MaxEntries {
		return nil, fmt.Errorf("bundle has %d entries; at most %d are read", len(b.Entry), MaxEntries)
	}
	out := &Mapped{NotMapped: map[string]int{}}
	ex := &clinical.Extraction{SourceType: clinical.SourceFHIRBundle, Facts: []clinical.Fact{}}
	// The date the bundle was current as of: facts without a date of their own take it
	asOf := b.Timestamp
	if asOf == "" && b.Meta != nil {
		asOf = b.Meta.LastUpdated
	}
	ex.DocumentDate = day(asOf)

	resources := make([]resource, 0, len(b.Entry))
	byRef := map[string]*resource{}
	for _, e := range b.Entry {
		var r resource
		if err := json.Unmarshal(e.Resource, &r); err != nil || r.ResourceType == "" {
			out.NotMapped["unreadable"]++
			continue
		}
		resources = append(resources, r)
		p := &resources[len(resources)-1]
		if e.FullURL != "" {
			byRef[e.FullURL] = p
		}
		if r.ID != "" {
			byRef[r.ResourceType+"/"+r.ID] = p
		}
	}

	for i := range resources {
		r := &resources[i]
		if r.Status == "entered-in-error" || hasCode(r.VerificationStatus, "entered-in-error") {
			out.EnteredInError++
			continue
		}
		var facts []clinical.Fact
		switch r.ResourceType {
		case "Patient":
			if ex.DocumentPatientName == "" {
				ex.DocumentPatientName = patientName(r)
			}
			continue
		case "Medication":
			continue // read through the medication's reference
		case "Condition":
			facts = condition(r)
		case "AllergyIntolerance":
			facts = allergy(r)
		case "MedicationRequest", "MedicationStatement":
			facts = medication(r, byRef)
		case "Observation":
			facts = observation(r)
		case "Immunization":
			facts = immunization(r)
		case "Procedure":
			facts = procedure(r)
		case "Encounter":
			facts = encounter(r)
		case "CarePlan":
			facts = carePlan(r)
		case "DiagnosticReport":
			if !imaging(r) && readThroughResults(r, byRef) {
				continue // a lab report: its results are read as Observations
			}
			facts = imagingReport(r)
		case "FamilyMemberHistory":
			facts = familyHistory(r)
		default:
			out.NotMapped[r.ResourceType]++
			continue
		}
		if facts == nil {
			out.NotMapped[r.ResourceType]++
		}
		for _, f := range facts {
			f.ID = fmt.Sprintf("fhir_%d", len(ex.Facts)+1)
			f.Tags = []string{f.FactType}
			f.Confidence = 1
			ex.Facts = append(ex.Facts, f)
		}
	}
	ex.Notes = notes(len(ex.Facts), out)
	out.Extraction = ex
	return out, nil
}

// notes says what was read, by count and resource type only
func notes(facts int, m *Mapped) string {
	s := fmt.Sprintf("Read %d facts from a FHIR R4 bundle by code.", facts)
	if m.EnteredInError > 0 {
		s += fmt.Sprintf(" Skipped %d entries the source marked as entered in error.", m.EnteredInError)
	}
	if len(m.NotMapped) > 0 {
		var kinds []string
		for k := range m.NotMapped {
			kinds = append(kinds, k)
		}
		sort.Strings(kinds)
		parts := make([]string, len(kinds))
		for i, k := range kinds {
			parts[i] = fmt.Sprintf("%s %d", k, m.NotMapped[k])
		}
		s += " Not read: " + strings.Join(parts, ", ") + "."
	}
	return s
}

func condition(r *resource) []clinical.Fact {
	name := wording(r.Code)
	if name == "" {
		return nil
	}
	f := clinical.Fact{FactType: "FACT_CONDITION", RawName: name, Assertion: assertion(r.VerificationStatus), Data: codes(r.Code)}
	f.Status = statusOf(r.ClinicalStatus, map[string]string{"active": "active", "recurrence": "active", "relapse": "active",
		"inactive": "resolved", "resolved": "resolved", "remission": "remission"})
	put(f.Data, "onset_date", day(r.OnsetDateTime))
	put(f.Data, "date", day(r.RecordedDate))
	return []clinical.Fact{f}
}

func allergy(r *resource) []clinical.Fact {
	name := wording(r.Code)
	if name == "" {
		return nil
	}
	f := clinical.Fact{FactType: "FACT_ALLERGY", RawName: name, Assertion: assertion(r.VerificationStatus), Data: codes(r.Code)}
	f.Status = statusOf(r.ClinicalStatus, map[string]string{"active": "active", "inactive": "resolved", "resolved": "resolved"})
	f.Data["allergen"] = name
	var reactions, severities []string
	for _, re := range r.Reaction {
		for _, m := range re.Manifestation {
			if w := wording(&m); w != "" {
				reactions = append(reactions, w)
			}
		}
		if re.Severity != "" {
			severities = append(severities, re.Severity)
		}
	}
	put(f.Data, "reaction", strings.Join(reactions, ", "))
	put(f.Data, "severity", strings.Join(severities, ", "))
	put(f.Data, "date", day(r.OnsetDateTime))
	if _, ok := f.Data["date"]; !ok {
		put(f.Data, "date", day(r.RecordedDate))
	}
	return []clinical.Fact{f}
}

func medication(r *resource, byRef map[string]*resource) []clinical.Fact {
	med := r.MedicationCodeableConcept
	if med == nil && r.MedicationReference != nil {
		if m := byRef[r.MedicationReference.Reference]; m != nil {
			med = m.Code
		}
	}
	name := wording(med)
	if name == "" {
		return nil
	}
	f := clinical.Fact{FactType: "FACT_MEDICATION", RawName: name, Assertion: "present", Data: codes(med)}
	f.Data["drug_name_raw"] = name
	switch r.Status {
	case "active":
		f.Status = "active"
	case "stopped":
		f.Status = "stopped"
	case "on-hold":
		f.Status = "on_hold"
	case "completed":
		f.Status = "completed"
	case "not-taken":
		f.Assertion, f.Status = "absent", "unknown"
	default: // draft, intended, cancelled, unknown: the source does not say it is taken
		f.Status = "unknown"
	}
	doses := r.DosageInstruction
	if r.ResourceType == "MedicationStatement" {
		doses = r.Dosage
	}
	if len(doses) > 0 {
		d := doses[0]
		put(f.Data, "dose_text", strings.TrimSpace(d.Text))
		for _, dr := range d.DoseAndRate {
			if q := dr.DoseQuantity; q != nil && q.Value != nil {
				if v, err := q.Value.Float64(); err == nil && unitOf(q) != "" {
					f.Data["dose_value"] = v
					f.Data["dose_unit"] = unitOf(q)
					break
				}
			}
		}
		put(f.Data, "route", wording(d.Route))
		put(f.Data, "frequency", frequency(d))
	}
	if r.EffectivePeriod != nil {
		put(f.Data, "start_date", day(r.EffectivePeriod.Start))
		put(f.Data, "end_date", day(r.EffectivePeriod.End))
	}
	put(f.Data, "start_date", day(r.EffectiveDateTime))
	put(f.Data, "date", day(r.AuthoredOn))
	return []clinical.Fact{f}
}

// frequency is the timing as the source coded it, or its repeat written out
// ("2 per 1 d"); it is copied, never converted
func frequency(d dosage) string {
	if d.Timing == nil {
		return ""
	}
	if c := d.Timing.Code; c != nil {
		if c.Text != "" {
			return c.Text
		}
		for _, cd := range c.Coding {
			if cd.Code != "" {
				return cd.Code
			}
		}
	}
	if rep := d.Timing.Repeat; rep != nil && rep.Frequency != nil && rep.Period != nil && rep.PeriodUnit != "" {
		return rep.Frequency.String() + " per " + rep.Period.String() + " " + rep.PeriodUnit
	}
	return ""
}

func observation(r *resource) []clinical.Fact {
	factType := "FACT_OBSERVATION"
	for _, c := range categories(r.Category) {
		switch c {
		case "laboratory":
			factType = "FACT_LAB"
		case "vital-signs":
			factType = "FACT_VITAL"
		case "social-history":
			factType = "FACT_SOCIAL_HISTORY"
		}
	}
	date := day(r.EffectiveDateTime)
	if date == "" {
		date = day(r.EffectiveInst)
	}
	if date == "" && r.EffectivePeriod != nil {
		date = day(r.EffectivePeriod.Start)
	}
	name := wording(r.Code)
	one := func(name string, code *concept, q *quantity, s *string, c *concept) *clinical.Fact {
		if name == "" {
			return nil
		}
		f := clinical.Fact{FactType: factType, RawName: name, Data: codes(code)}
		if factType == "FACT_OBSERVATION" || factType == "FACT_SOCIAL_HISTORY" {
			f.Assertion = "present"
		}
		if factType == "FACT_LAB" {
			f.Data["test_name"] = name
		}
		switch {
		case q != nil && q.Value != nil:
			if v, err := q.Value.Float64(); err == nil {
				f.Data["value"] = v
			} else {
				f.Data["value"] = q.Value.String()
			}
			put(f.Data, "unit", unitOf(q))
		case s != nil:
			put(f.Data, "value", strings.TrimSpace(*s))
		case c != nil:
			put(f.Data, "value", wording(c))
		}
		if len(r.ReferenceRange) > 0 {
			put(f.Data, "reference_range", r.ReferenceRange[0].Text)
		}
		put(f.Data, "collection_date", date)
		return &f
	}
	var facts []clinical.Fact
	if r.ValueQuantity != nil || r.ValueString != nil || r.ValueConcept != nil || len(r.Component) == 0 {
		if f := one(name, r.Code, r.ValueQuantity, r.ValueString, r.ValueConcept); f != nil {
			facts = append(facts, *f)
		}
	}
	for _, c := range r.Component {
		if f := one(wording(c.Code), c.Code, c.ValueQuantity, c.ValueString, nil); f != nil {
			facts = append(facts, *f)
		}
	}
	return facts
}

func immunization(r *resource) []clinical.Fact {
	name := wording(r.VaccineCode)
	if name == "" {
		return nil
	}
	f := clinical.Fact{FactType: "FACT_IMMUNIZATION", RawName: name, Data: codes(r.VaccineCode)}
	switch r.Status {
	case "completed":
		f.Assertion = "present"
	case "not-done":
		f.Assertion = "absent"
	default:
		f.Assertion = "unknown"
	}
	put(f.Data, "date_administered", day(r.OccurrenceDateTime))
	return []clinical.Fact{f}
}

func procedure(r *resource) []clinical.Fact {
	name := wording(r.Code)
	if name == "" {
		return nil
	}
	f := clinical.Fact{FactType: "FACT_PROCEDURE", RawName: name, Data: codes(r.Code)}
	switch r.Status {
	case "completed", "in-progress", "stopped":
		f.Assertion = "present"
	case "not-done":
		f.Assertion = "absent"
	default: // preparation, on-hold, unknown: not stated as done
		f.Assertion = "unknown"
	}
	date := day(r.PerformedDateTime)
	if date == "" && r.PerformedPeriod != nil {
		date = day(r.PerformedPeriod.Start)
	}
	put(f.Data, "procedure_date", date)
	return []clinical.Fact{f}
}

// encounter is a visit that happened or is happening. A planned or
// cancelled visit is not one: it stays unread, counted.
func encounter(r *resource) []clinical.Fact {
	switch r.Status {
	case "planned", "cancelled":
		return nil
	}
	name := ""
	for i := range r.Type {
		if name = wording(&r.Type[i]); name != "" {
			break
		}
	}
	if name == "" {
		name = wording(r.ServiceType)
	}
	class := ""
	if r.Class != nil {
		class = wording(&concept{Coding: []coding{*r.Class}})
	}
	if name == "" {
		name = class
	}
	if name == "" {
		return nil
	}
	var codeOf *concept
	if len(r.Type) > 0 {
		codeOf = &r.Type[0]
	}
	f := clinical.Fact{FactType: "FACT_ENCOUNTER", RawName: name, Data: codes(codeOf)}
	put(f.Data, "encounter_type", class)
	put(f.Data, "encounter_status", r.Status)
	put(f.Data, "reason", joinWording(r.ReasonCode))
	if r.Period != nil {
		put(f.Data, "encounter_date", day(r.Period.Start))
		put(f.Data, "end_date", day(r.Period.End))
	}
	return []clinical.Fact{f}
}

// carePlan is one instruction: the plan as titled or described, with its
// activities in their own words. Draft and revoked plans stay unread, counted.
func carePlan(r *resource) []clinical.Fact {
	switch r.Status {
	case "draft", "revoked":
		return nil
	}
	var activities []string
	for _, a := range r.Activity {
		if a.Detail == nil {
			continue
		}
		w := strings.TrimSpace(a.Detail.Description)
		if w == "" {
			w = wording(a.Detail.Code)
		}
		if w != "" {
			activities = append(activities, w)
		}
	}
	name := strings.TrimSpace(r.Title)
	if name == "" {
		name = strings.TrimSpace(r.Description)
	}
	if name == "" {
		name = joinWording(conceptsOf(r.Category))
	}
	if name == "" {
		name = strings.Join(activities, "; ")
	}
	if name == "" {
		return nil
	}
	f := clinical.Fact{FactType: "FACT_INSTRUCTION", RawName: name, Data: map[string]interface{}{"instruction_type": "care_plan"}}
	if name != strings.TrimSpace(r.Description) {
		put(f.Data, "description", strings.TrimSpace(r.Description))
	}
	if len(activities) > 0 {
		f.Data["activities"] = activities
	}
	put(f.Data, "plan_status", r.Status)
	put(f.Data, "intent", r.Intent)
	if r.Period != nil {
		put(f.Data, "start_date", day(r.Period.Start))
		put(f.Data, "end_date", day(r.Period.End))
	}
	return []clinical.Fact{f}
}

// imagingCategories are diagnostic service sections (HL7 v2 table 0074, and
// the LOINC radiology part) that mark a report as imaging
var imagingCategories = map[string]bool{
	"RAD": true, "CT": true, "CUS": true, "NMR": true, "NMS": true, "OUS": true, "RUS": true, "VUS": true, "XRC": true,
	"LP29684-5": true, "imaging": true,
}

func imaging(r *resource) bool {
	for _, c := range categories(r.Category) {
		if imagingCategories[c] {
			return true
		}
	}
	return false
}

// readThroughResults is true for a report with no conclusion of its own
// whose every result is an Observation in the bundle
func readThroughResults(r *resource, byRef map[string]*resource) bool {
	if strings.TrimSpace(r.Conclusion) != "" || len(r.ConclusionCode) > 0 || len(r.Result) == 0 {
		return false
	}
	for _, ref := range r.Result {
		if o := byRef[ref.Reference]; o == nil || o.ResourceType != "Observation" {
			return false
		}
	}
	return true
}

// imagingReport is an imaging study and the report's conclusion, as written.
// Any other report that is not read through its results stays unread, counted.
func imagingReport(r *resource) []clinical.Fact {
	if !imaging(r) {
		return nil
	}
	name := wording(r.Code)
	if name == "" {
		return nil
	}
	f := clinical.Fact{FactType: "FACT_IMAGING_REPORT", RawName: name, Data: codes(r.Code)}
	switch r.Status {
	case "final", "amended", "corrected", "appended", "preliminary", "partial":
		f.Assertion = "present"
	case "cancelled":
		f.Assertion = "absent"
	default: // registered, unknown: no result stated
		f.Assertion = "unknown"
	}
	put(f.Data, "report_status", r.Status)
	put(f.Data, "conclusion", strings.TrimSpace(r.Conclusion))
	put(f.Data, "findings", joinWording(r.ConclusionCode))
	date := day(r.EffectiveDateTime)
	if date == "" && r.EffectivePeriod != nil {
		date = day(r.EffectivePeriod.Start)
	}
	if date == "" {
		date = day(r.Issued)
	}
	put(f.Data, "date", date)
	return []clinical.Fact{f}
}

// familyHistory is one fact per condition a relative had, about the family,
// never the patient
func familyHistory(r *resource) []clinical.Fact {
	relative := wording(r.Relationship)
	var facts []clinical.Fact
	for _, c := range r.Condition {
		name := wording(c.Code)
		if name == "" {
			continue
		}
		f := clinical.Fact{FactType: "FACT_FAMILY_HISTORY", RawName: name, Assertion: "present", Subject: clinical.SubjectFamily, Data: codes(c.Code)}
		f.Data["condition"] = name
		put(f.Data, "relative", relative)
		if q := c.OnsetAge; q != nil && q.Value != nil {
			put(f.Data, "onset_age", strings.TrimSpace(q.Value.String()+" "+unitOf(q)))
		}
		put(f.Data, "onset", strings.TrimSpace(c.OnsetString))
		put(f.Data, "outcome", wording(c.Outcome))
		if c.ContributedToDeath != nil {
			f.Data["contributed_to_death"] = *c.ContributedToDeath
		}
		put(f.Data, "date", day(r.Date))
		facts = append(facts, f)
	}
	return facts
}

// assertion maps a verification status to polarity. With none, the source
// states the item: present. Confirmed says the same.
func assertion(v *concept) string {
	switch {
	case hasCode(v, "refuted"):
		return "absent"
	case hasCode(v, "provisional"), hasCode(v, "differential"):
		return "possible"
	case hasCode(v, "unconfirmed"):
		return "unknown"
	}
	return "present"
}

func statusOf(c *concept, table map[string]string) string {
	if c != nil {
		for _, cd := range c.Coding {
			if s := table[cd.Code]; s != "" {
				return s
			}
		}
	}
	return "unknown"
}

func hasCode(c *concept, code string) bool {
	if c == nil {
		return false
	}
	for _, cd := range c.Coding {
		if cd.Code == code {
			return true
		}
	}
	return false
}

// wording is the source's text for a concept: its text, else the first
// display, else the first code with its system
func wording(c *concept) string {
	if c == nil {
		return ""
	}
	if t := strings.TrimSpace(c.Text); t != "" {
		return t
	}
	for _, cd := range c.Coding {
		if d := strings.TrimSpace(cd.Display); d != "" {
			return d
		}
	}
	for _, cd := range c.Coding {
		if cd.Code != "" {
			if key := codeKeys[cd.System]; key != "" {
				return strings.ToUpper(key) + " " + cd.Code
			}
			return cd.Code
		}
	}
	return ""
}

// codes keeps the codes the source gave, in the data fields the store reads
func codes(c *concept) map[string]interface{} {
	data := map[string]interface{}{}
	if c == nil {
		return data
	}
	for _, cd := range c.Coding {
		if key := codeKeys[cd.System]; key != "" && cd.Code != "" {
			if _, seen := data[key]; !seen {
				data[key] = cd.Code
			}
		}
	}
	return data
}

// joinWording is each concept's wording, in order, joined
func joinWording(cs []concept) string {
	var out []string
	for i := range cs {
		if w := wording(&cs[i]); w != "" {
			out = append(out, w)
		}
	}
	return strings.Join(out, "; ")
}

func conceptsOf(raw json.RawMessage) []concept {
	var cs []concept
	if json.Unmarshal(raw, &cs) != nil {
		return nil
	}
	return cs
}

func unitOf(q *quantity) string {
	if u := strings.TrimSpace(q.Unit); u != "" {
		return u
	}
	return strings.TrimSpace(q.Code)
}

func categories(raw json.RawMessage) []string {
	var concepts []concept
	if json.Unmarshal(raw, &concepts) != nil {
		return nil
	}
	var out []string
	for _, c := range concepts {
		for _, cd := range c.Coding {
			out = append(out, cd.Code)
		}
	}
	return out
}

func patientName(r *resource) string {
	for _, preferOfficial := range []bool{true, false} {
		for _, n := range r.Name {
			if preferOfficial && n.Use != "official" {
				continue
			}
			if n.Text != "" {
				return n.Text
			}
			if name := strings.TrimSpace(strings.Join(append(append([]string{}, n.Given...), n.Family), " ")); name != "" {
				return name
			}
		}
	}
	return ""
}

// day is the date part of a FHIR date or dateTime: "2026", "2026-01" and
// "2026-01-15T10:00:00Z" keep only what they state
func day(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		s = s[:10]
	}
	if len(s) != 10 {
		// a year or a month is not a day; it stays out rather than being filled in
		return ""
	}
	if _, err := strconv.Atoi(s[:4]); err != nil {
		return ""
	}
	return s
}

func put(data map[string]interface{}, key, value string) {
	if value != "" {
		if _, set := data[key]; !set {
			data[key] = value
		}
	}
}
