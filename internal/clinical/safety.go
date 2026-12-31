package clinical

// Safety-critical minimum: fact types whose payload is schema-checked even
// though data is otherwise free-form (docs/data-model/ENVELOPE.md §3).
// Extraction stores a failing fact with needs_review and the reasons; strict
// writes (API, MCP) refuse it.

// Review reasons (stable codes, no clinical content)
const (
	ReviewAllergyNoAllergen    = "allergy_missing_allergen"
	ReviewAllergyNoReaction    = "allergy_missing_reaction"
	ReviewHighAlertNoName      = "high_alert_medication_missing_name"
	ReviewHighAlertNoDose      = "high_alert_medication_missing_dose"
	ReviewHighAlertDoseUnknown = "high_alert_medication_dose_unknown"
	ReviewPregnancyUndated     = "pregnancy_status_undated"
	ReviewRenalValueMissing    = "renal_function_value_not_numeric"
	ReviewSafetyLabUnit        = "safety_lab_unit_unrecognized"
	ReviewSafetyLabValue       = "safety_lab_value_not_numeric"
	ReviewLowConfidenceSafety  = "safety_fact_low_confidence"
	ReviewMedicationUnlisted   = "medication_not_named"
)

// highAlertClasses are medication classes where a wrong or missing dose causes serious harm
// (anticoagulants, insulin, opioids, digoxin, lithium, chemotherapy, methotrexate-type
// antimetabolites, sulfonylureas). Descendants are included except opioid antagonists.
var highAlertClasses = []string{
	"MEDCLASS_ANTICOAGULANT", "MEDCLASS_INSULIN", "MEDCLASS_OPIOID", "MEDCLASS_DIGITALIS", "MEDCLASS_LITHIUM",
	"MEDCLASS_CHEMOTHERAPY", "MEDCLASS_ANTIMETABOLITE", "MEDCLASS_SULFONYLUREA",
}

var notHighAlert = map[string]bool{"MEDCLASS_OPIOID_ANTAGONIST": true}

// pregnancyStatusTags mark facts that state whether the patient is pregnant
var pregnancyStatusTags = []string{"DEMO_PREGNANCY_STATUS", "LAB_PREGNANCY"}

// safetyConfidence is the confidence below which a safety-critical fact needs review
const safetyConfidence = 0.5

// medicationConfidence is the same for any current medication: a misread drug
// name is a different drug. The thresholds here are our choice, not measured.
const medicationConfidence = 0.7

// instructionConfidence is the same for an instruction to the patient: a
// misread follow-up date or "stop" is acted on.
const instructionConfidence = 0.7

// UnlistedMedication reports whether a medication fact says the patient takes
// medicines the source does not name ("taking treatment")
func UnlistedMedication(data map[string]interface{}) bool {
	unlisted, _ := data["drug_unlisted"].(bool)
	return unlisted
}

// IsHighAlert reports whether the fact is a medication in a high-alert class
func (o *Ontology) IsHighAlert(tags []string) bool {
	for _, class := range highAlertClasses {
		for _, d := range o.Descendants(class) {
			if !notHighAlert[d] && hasTag(tags, d) {
				return true
			}
		}
	}
	return false
}

// currentMedication reports whether the fact is a medication the patient takes
func currentMedication(f *Fact, env Envelope) bool {
	return f.FactType == "FACT_MEDICATION" && env.Assertion == AssertionPresent &&
		env.Status != StatusStopped && env.Status != StatusCompleted
}

// statedUnknowns returns what a current medication openly says is unknown: its
// name, or the dose of a high-alert drug. A caller may record that; on a
// document it means someone has to find out.
func statedUnknowns(f *Fact, env Envelope, o *Ontology) []string {
	if !currentMedication(f, env) {
		return nil
	}
	var reasons []string
	if UnlistedMedication(f.Data) {
		reasons = append(reasons, ReviewMedicationUnlisted)
	}
	_, hasDose := numberOf(f.Data["dose_value"])
	if unknown, _ := f.Data["dose_unknown"].(bool); unknown && !hasDose && o.IsHighAlert(f.Tags) {
		reasons = append(reasons, ReviewHighAlertDoseUnknown)
	}
	return reasons
}

// SafetyReview returns the safety-critical rules a fact fails (empty when it passes)
func SafetyReview(f *Fact, env Envelope, q *Quantity, tsSource string, o *Ontology) []string {
	var reasons []string
	critical := false
	minConfidence := safetyConfidence
	switch f.FactType {
	case "FACT_ALLERGY":
		critical = true
		if env.Assertion == AssertionPresent {
			if firstString(f.Data, "allergen") == "" {
				reasons = append(reasons, ReviewAllergyNoAllergen)
			}
			// "unknown" is an explicit answer; a missing reaction is not
			if firstString(f.Data, "reaction") == "" {
				reasons = append(reasons, ReviewAllergyNoReaction)
			}
		}
	case "FACT_MEDICATION":
		if !currentMedication(f, env) {
			break
		}
		critical = true
		minConfidence = medicationConfidence
		if o.IsHighAlert(f.Tags) {
			if firstString(f.Data, "drug_name_raw", "drug_name", "drug_name_inn") == "" {
				reasons = append(reasons, ReviewHighAlertNoName)
			}
			_, hasDose := numberOf(f.Data["dose_value"])
			doseUnknown, _ := f.Data["dose_unknown"].(bool)
			if !(hasDose && firstString(f.Data, "dose_unit") != "") && firstString(f.Data, "dose_text") == "" && !doseUnknown {
				reasons = append(reasons, ReviewHighAlertNoDose)
			}
		}
	case "FACT_INSTRUCTION":
		critical = true
		minConfidence = instructionConfidence
	case "FACT_LAB", "FACT_VITAL":
		a, known := analytes[analyteOf(f, q)]
		if !known || !a.safety || env.Assertion != AssertionPresent {
			break
		}
		critical = true
		switch {
		case q == nil && a.renal:
			reasons = append(reasons, ReviewRenalValueMissing)
		case q == nil && f.Data["value"] != nil:
			reasons = append(reasons, ReviewSafetyLabValue)
		case q != nil && q.Normalized == nil:
			reasons = append(reasons, ReviewSafetyLabUnit)
		}
	}
	for _, t := range pregnancyStatusTags {
		if hasTag(f.Tags, t) {
			critical = true
			// Pregnancy status expires: without a date it cannot be treated as current
			if tsSource == TSReceived && env.Assertion != AssertionUnknown {
				reasons = append(reasons, ReviewPregnancyUndated)
			}
			break
		}
	}
	if critical && f.Confidence < minConfidence {
		reasons = append(reasons, ReviewLowConfidenceSafety)
	}
	return reasons
}

// analyteOf returns the analyte from the quantity, or identifies it when the fact has no numeric value
func analyteOf(f *Fact, q *Quantity) string {
	if q != nil {
		return q.Analyte
	}
	return identifyAnalyte(f)
}
