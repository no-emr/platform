package clinical

import (
	"strings"
)

// The fact envelope: fields every stored fact carries regardless of type
// (docs/data-model/ENVELOPE.md). The type-specific payload stays free-form in data.

// Assertion is the polarity of a fact: whether the source says it holds
const (
	AssertionPresent  = "present"  // the source says it holds
	AssertionAbsent   = "absent"   // explicitly denied or negative ("no chest pain", "NKDA")
	AssertionPossible = "possible" // suspected, probable, rule-out, at risk
	AssertionUnknown  = "unknown"  // the source says it cannot be determined
)

// Subject is who the fact is about
const (
	SubjectPatient = "patient"
	SubjectFamily  = "family"
)

// Clinical status values. Only medications, conditions and allergies carry one.
const (
	StatusActive    = "active"
	StatusStopped   = "stopped"
	StatusOnHold    = "on_hold"
	StatusCompleted = "completed"
	StatusResolved  = "resolved"
	StatusRemission = "remission"
	StatusUnknown   = "unknown"
)

// TS sources: where a fact's clinical time came from
const (
	TSStated   = "stated"   // a date given for the fact itself (collection date, start date, onset)
	TSDocument = "document" // the date of the document the fact came from
	TSReceived = "received" // no date in the source; the time NoEMR received it
)

var assertions = map[string]bool{AssertionPresent: true, AssertionAbsent: true, AssertionPossible: true, AssertionUnknown: true}

// assertionSynonyms maps values models and integrations commonly send to the canonical assertion
var assertionSynonyms = map[string]string{
	"negated": AssertionAbsent, "negative": AssertionAbsent, "denied": AssertionAbsent, "refuted": AssertionAbsent,
	"no": AssertionAbsent, "none": AssertionAbsent, "affirmed": AssertionPresent, "positive": AssertionPresent,
	"confirmed": AssertionPresent, "yes": AssertionPresent, "suspected": AssertionPossible, "probable": AssertionPossible,
	"rule_out": AssertionPossible, "ruled_out": AssertionAbsent,
}

// assertionTags maps ASSERT_* tags to the assertion they imply
var assertionTags = map[string]string{
	"ASSERT_PRESENT": AssertionPresent, "ASSERT_HISTORY_OF": AssertionPresent, "ASSERT_RESOLVED": AssertionPresent,
	"ASSERT_IMPROVING": AssertionPresent, "ASSERT_WORSENING": AssertionPresent, "ASSERT_STABLE": AssertionPresent,
	"ASSERT_FAMILY_HISTORY": AssertionPresent, "ASSERT_NEGATED": AssertionAbsent, "ASSERT_SUSPECTED": AssertionPossible,
	"ASSERT_RULE_OUT": AssertionPossible, "ASSERT_RISK_FOR": AssertionPossible, "ASSERT_UNKNOWN": AssertionUnknown,
}

// measurementTypes record that something was measured, given or happened; they
// carry no polarity, so a missing assertion means present. Every other fact type
// (symptoms, conditions, allergies, medications, findings, history) needs an
// explicit polarity because "no X" is a common, dangerous misreading.
var measurementTypes = map[string]bool{
	"FACT_LAB": true, "FACT_VITAL": true, "FACT_ENCOUNTER": true, "FACT_INSTRUCTION": true,
}

// tagForAssertion is the ASSERT_* tag kept on a fact for search when it has none that agrees
var tagForAssertion = map[string]string{
	AssertionPresent: "ASSERT_PRESENT", AssertionAbsent: "ASSERT_NEGATED",
	AssertionPossible: "ASSERT_SUSPECTED", AssertionUnknown: "ASSERT_UNKNOWN",
}

// statusesByType are the clinical statuses allowed per fact type; other types have none
var statusesByType = map[string]map[string]bool{
	"FACT_MEDICATION": {StatusActive: true, StatusStopped: true, StatusOnHold: true, StatusCompleted: true, StatusUnknown: true},
	"FACT_CONDITION":  {StatusActive: true, StatusResolved: true, StatusRemission: true, StatusUnknown: true},
	"FACT_ALLERGY":    {StatusActive: true, StatusResolved: true, StatusUnknown: true},
}

// statusSynonyms maps free-text status wording to a canonical status, per fact type
var statusSynonyms = map[string]map[string]string{
	"FACT_MEDICATION": {
		"current": StatusActive, "continue": StatusActive, "continued": StatusActive, "ongoing": StatusActive,
		"taking": StatusActive, "started": StatusActive, "new": StatusActive, "prescribed": StatusActive,
		"increased": StatusActive, "decreased": StatusActive, "changed": StatusActive,
		"discontinued": StatusStopped, "d/c": StatusStopped, "dc": StatusStopped, "dc'd": StatusStopped,
		"stop": StatusStopped, "ceased": StatusStopped, "not taking": StatusStopped,
		"held": StatusOnHold, "hold": StatusOnHold, "on hold": StatusOnHold, "paused": StatusOnHold, "suspended": StatusOnHold,
		"complete": StatusCompleted, "finished": StatusCompleted, "course completed": StatusCompleted,
	},
	"FACT_CONDITION": {
		"stable": StatusActive, "worsening": StatusActive, "improving": StatusActive, "controlled": StatusActive,
		"uncontrolled": StatusActive, "chronic": StatusActive, "ongoing": StatusActive, "current": StatusActive,
		"cured": StatusResolved, "healed": StatusResolved, "inactive": StatusResolved, "in remission": StatusRemission,
	},
	"FACT_ALLERGY": {"current": StatusActive, "confirmed": StatusActive, "outgrown": StatusResolved, "inactive": StatusResolved},
}

// NormalizeAssertion returns the canonical assertion for v, or "" when v is not one
func NormalizeAssertion(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if assertions[v] {
		return v
	}
	return assertionSynonyms[strings.ReplaceAll(v, " ", "_")]
}

// HasStatus reports whether facts of factType carry a clinical status
func HasStatus(factType string) bool {
	return statusesByType[factType] != nil
}

// NormalizeStatus returns the canonical clinical status of v for factType, or "" when v is not one
func NormalizeStatus(factType, v string) string {
	allowed := statusesByType[factType]
	if allowed == nil {
		return ""
	}
	v = strings.ToLower(strings.TrimSpace(v))
	if allowed[v] {
		return v
	}
	return statusSynonyms[factType][v]
}

// Envelope is the resolved envelope of one fact
type Envelope struct {
	Assertion string
	Subject   string
	// Status is empty for fact types without a clinical status
	Status string
}

// resolveEnvelope derives the envelope from the fact's explicit fields, then
// its tags and data. It returns problems when the polarity is missing or
// contradictory: a fact is never assumed present by default.
func resolveEnvelope(f *Fact, defaultMedicationActive bool) (Envelope, []string) {
	var env Envelope
	var problems []string

	// Polarity: explicit field, else the ASSERT_* tags, which must agree
	tagAssertions := map[string]bool{}
	for _, t := range f.Tags {
		if a, ok := assertionTags[t]; ok {
			tagAssertions[a] = true
		}
	}
	if f.Assertion != "" {
		env.Assertion = NormalizeAssertion(f.Assertion)
		if env.Assertion == "" {
			problems = append(problems, "assertion must be present, absent, possible or unknown")
		}
	} else if present, ok := f.Data["present"].(bool); ok && f.FactType == "FACT_SYMPTOM" {
		env.Assertion = AssertionAbsent
		if present {
			env.Assertion = AssertionPresent
		}
	} else if len(tagAssertions) == 1 {
		for a := range tagAssertions {
			env.Assertion = a
		}
	} else if len(tagAssertions) > 1 {
		problems = append(problems, "ASSERT_* tags contradict each other; set assertion explicitly")
	} else if measurementTypes[f.FactType] {
		env.Assertion = AssertionPresent
	} else {
		problems = append(problems, "assertion is required (present, absent, possible or unknown)")
	}
	if env.Assertion != "" && len(tagAssertions) > 0 && !tagAssertions[env.Assertion] {
		// ASSERT_HISTORY_OF etc. imply present; only a direct contradiction is a problem
		if env.Assertion == AssertionAbsent || tagAssertions[AssertionAbsent] {
			problems = append(problems, "assertion contradicts the ASSERT_* tags")
		}
	}

	// Subject: explicit, else family history tags/types, else the patient
	switch strings.ToLower(strings.TrimSpace(f.Subject)) {
	case "", SubjectPatient:
		env.Subject = SubjectPatient
		if f.Subject == "" && (f.FactType == "FACT_FAMILY_HISTORY" || hasTag(f.Tags, "ASSERT_FAMILY_HISTORY") || firstString(f.Data, "family_member") != "") {
			env.Subject = SubjectFamily
		}
	case SubjectFamily:
		env.Subject = SubjectFamily
	default:
		problems = append(problems, "subject must be patient or family")
	}

	// Clinical status: explicit, else data.status wording, else tags, else unknown
	if HasStatus(f.FactType) {
		switch {
		case f.Status != "":
			env.Status = NormalizeStatus(f.FactType, f.Status)
			if env.Status == "" {
				problems = append(problems, "status is not valid for "+f.FactType)
			}
		case NormalizeStatus(f.FactType, firstString(f.Data, "status")) != "":
			env.Status = NormalizeStatus(f.FactType, firstString(f.Data, "status"))
		case f.FactType != "FACT_MEDICATION" && hasTag(f.Tags, "ASSERT_RESOLVED"):
			env.Status = StatusResolved
		case f.FactType == "FACT_MEDICATION" && (hasTag(f.Tags, "TEMP_PAST") || hasTag(f.Tags, "ASSERT_HISTORY_OF")):
			env.Status = StatusStopped
		case f.FactType == "FACT_MEDICATION" && defaultMedicationActive:
			env.Status = StatusActive
		default:
			env.Status = StatusUnknown
		}
	} else if f.Status != "" {
		problems = append(problems, f.FactType+" does not carry a status")
	}
	return env, problems
}

// envelopeTags keeps the ASSERT_* tags consistent with the resolved assertion
func envelopeTags(tags []string, env Envelope, o *Ontology) []string {
	for _, t := range tags {
		if assertionTags[t] == env.Assertion {
			return tags
		}
	}
	if tag := tagForAssertion[env.Assertion]; tag != "" && o.Has(tag) {
		return append(tags, tag)
	}
	return tags
}

func hasTag(tags []string, tag string) bool {
	for _, t := range tags {
		if t == tag {
			return true
		}
	}
	return false
}
