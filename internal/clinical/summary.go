package clinical

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// lowConfidence marks facts the patient should double-check
const lowConfidence = 0.7

// factNoun gives the singular/plural patient-facing noun per fact type
var factNoun = map[string][2]string{
	"FACT_MEDICATION":        {"medication", "medications"},
	"FACT_CONDITION":         {"condition", "conditions"},
	"FACT_SYMPTOM":           {"symptom", "symptoms"},
	"FACT_PROCEDURE":         {"procedure", "procedures"},
	"FACT_LAB":               {"lab result", "lab results"},
	"FACT_VITAL":             {"vital sign", "vital signs"},
	"FACT_OBSERVATION":       {"observation", "observations"},
	"FACT_IMAGING_REPORT":    {"imaging finding", "imaging findings"},
	"FACT_ALLERGY":           {"allergy", "allergies"},
	"FACT_IMMUNIZATION":      {"vaccination", "vaccinations"},
	"FACT_ENCOUNTER":         {"visit", "visits"},
	"FACT_INSTRUCTION":       {"instruction", "instructions"},
	"FACT_DEVICE":            {"device", "devices"},
	"FACT_SOCIAL_HISTORY":    {"lifestyle note", "lifestyle notes"},
	"FACT_FAMILY_HISTORY":    {"family history item", "family history items"},
	"FACT_FUNCTIONAL_STATUS": {"functional status note", "functional status notes"},
}

// factOrder is the order fact groups appear in the summary
var factOrder = []string{
	"FACT_MEDICATION", "FACT_ALLERGY", "FACT_CONDITION", "FACT_LAB", "FACT_VITAL", "FACT_SYMPTOM",
	"FACT_PROCEDURE", "FACT_IMMUNIZATION", "FACT_IMAGING_REPORT", "FACT_INSTRUCTION", "FACT_ENCOUNTER",
	"FACT_DEVICE", "FACT_FAMILY_HISTORY", "FACT_SOCIAL_HISTORY", "FACT_FUNCTIONAL_STATUS", "FACT_OBSERVATION",
}

var documentNoun = map[string]string{
	SourcePrescriptionImage: "this prescription",
	SourceLabPDF:            "this lab report",
	SourceClinicalNote:      "this note",
	SourceVoiceNote:         "your voice note",
	SourceUserText:          "your message",
	SourceFHIRBundle:        "this record",
	SourceHL7v2:             "this message",
}

// DocumentSummary renders the plain-text summary of one document from the
// facts stored from it and the number the model gave that were not stored.
// Clients fetch it with the document; events carry only IDs and counts.
func DocumentSummary(sourceType string, facts []StoredFact, rejected int) string {
	out := Outcome{RejectedFacts: rejected}
	for _, f := range facts {
		out.Facts = append(out.Facts, NewFact{FactType: f.FactType, RawName: f.RawName, Data: f.Data, Confidence: f.Confidence,
			Assertion: f.Assertion, Subject: f.Subject, Status: f.Status, Quantity: f.Quantity, ReviewReasons: f.ReviewReasons})
		if f.NeedsReview {
			out.NeedsReview++
		}
	}
	return HumanSummary(sourceType, out)
}

// FailedDocumentSummary is the plain-text summary of a document that could not be read
func FailedDocumentSummary(sourceType string) string {
	doc := documentNoun[sourceType]
	if doc == "" {
		doc = "this document"
	}
	return fmt.Sprintf("I couldn't read %s. Please try again later, or send a clearer photo of the whole page.", doc)
}

// HumanSummary renders the patient-facing reply for stored facts. It is
// deterministic and never contains JSON.
func HumanSummary(sourceType string, out Outcome) string {
	doc := documentNoun[sourceType]
	if doc == "" {
		doc = "this document"
	}

	if len(out.Facts) == 0 {
		if out.RejectedFacts > 0 {
			return fmt.Sprintf("I couldn't read %s clearly enough to save anything. Please send a sharper, well-lit photo of the whole page.", doc)
		}
		return fmt.Sprintf("I didn't find any medical details in %s. If it is a prescription or lab report, please send a clearer photo of the whole page.", doc)
	}

	groups := map[string][]NewFact{}
	for _, f := range out.Facts {
		groups[f.FactType] = append(groups[f.FactType], f)
	}

	var parts []string
	unclear := out.RejectedFacts
	for _, ft := range factOrder {
		facts := groups[ft]
		if len(facts) == 0 {
			continue
		}
		names := make([]string, 0, len(facts))
		for _, f := range facts {
			names = append(names, describeFact(f))
			if f.Confidence < lowConfidence {
				unclear++
			}
		}
		noun := factNoun[ft]
		label := noun[0]
		if len(facts) > 1 {
			label = noun[1]
		}
		parts = append(parts, fmt.Sprintf("%d %s: %s", len(facts), label, strings.Join(names, "; ")))
	}

	var b strings.Builder
	if len(parts) == 1 {
		fmt.Fprintf(&b, "I read %s from %s.", parts[0], doc)
	} else {
		fmt.Fprintf(&b, "I read the following from %s:", doc)
		for _, p := range parts {
			b.WriteString("\n- ")
			b.WriteString(p)
		}
	}
	switch {
	case unclear == 1:
		b.WriteString("\n1 item was unclear, so please double-check it.")
	case unclear > 1:
		fmt.Fprintf(&b, "\n%d items were unclear, so please double-check them.", unclear)
	}
	switch {
	case out.NeedsReview == 1:
		b.WriteString("\n1 item is unclear or missing an important detail (such as a drug name, dose, unit or instruction) and needs to be confirmed by your doctor.")
	case out.NeedsReview > 1:
		fmt.Fprintf(&b, "\n%d items are unclear or missing an important detail (such as a drug name, dose, unit or instruction) and need to be confirmed by your doctor.", out.NeedsReview)
	}
	b.WriteString("\nThis is saved to your record. Always confirm medication details with your doctor or pharmacist.")
	return b.String()
}

// describeFact renders one fact as a short phrase, stating negatives and
// uncertainty explicitly ("no chest pain", "pneumonia (possible)")
func describeFact(f NewFact) string {
	phrase := describeValue(f)
	if f.Subject == SubjectFamily {
		phrase = "family history of " + phrase
	}
	switch f.Assertion {
	case AssertionAbsent:
		if f.FactType == "FACT_ALLERGY" {
			return "no known allergy (" + phrase + ")"
		}
		return "no " + phrase
	case AssertionPossible:
		return phrase + " (possible)"
	case AssertionUnknown:
		return phrase + " (not known)"
	}
	if f.Status == StatusStopped || f.Status == StatusCompleted || f.Status == StatusResolved {
		return phrase + " (" + f.Status + ")"
	}
	return phrase
}

func describeValue(f NewFact) string {
	switch f.FactType {
	case "FACT_MEDICATION":
		if UnlistedMedication(f.Data) {
			return "other medicines, not named (" + f.RawName + ")"
		}
		name := firstString(f.Data, "drug_name_raw", "drug_name")
		if name == "" {
			name = f.RawName
		}
		phrase := name
		if dose := formatAmount(f.Data["dose_value"], firstString(f.Data, "dose_unit")); dose != "" {
			phrase += " " + dose
		} else if unknown, _ := f.Data["dose_unknown"].(bool); unknown {
			phrase += " (dose not stated)"
		} else if text := firstString(f.Data, "dose_text"); text != "" {
			phrase += " " + text
		}
		// "2 mg, ½ tablet": the strength alone would overstate the dose
		if amount := humanAmount(formatAmount(f.Data["amount_per_dose"], ""), f.RawName); amount != "" {
			phrase += ", " + amount
		}
		if freq := humanFrequency(firstString(f.Data, "frequency")); freq != "" {
			phrase += " " + freq
		}
		return phrase
	case "FACT_LAB":
		name := firstString(f.Data, "test_name")
		if name == "" {
			name = f.RawName
		}
		if v := formatAmount(f.Data["value"], firstString(f.Data, "unit")); v != "" {
			name += " " + v
		}
		if interp := firstString(f.Data, "interpretation"); interp != "" && interp != "normal" {
			name += " (" + strings.ReplaceAll(interp, "_", " ") + ")"
		}
		return name
	case "FACT_VITAL":
		if sys, dia := f.Data["systolic"], f.Data["diastolic"]; sys != nil && dia != nil {
			return fmt.Sprintf("blood pressure %s/%s", formatNumber(sys), formatNumber(dia))
		}
	case "FACT_ALLERGY":
		if a := firstString(f.Data, "allergen"); a != "" {
			if r := firstString(f.Data, "reaction"); r != "" {
				return a + " (" + r + ")"
			}
			return a
		}
	case "FACT_CONDITION":
		if c := firstString(f.Data, "condition_raw"); c != "" {
			return c
		}
	}
	return f.RawName
}

var (
	// scheduleSlots is a written daily schedule: morning-noon-night, or four times a day
	scheduleSlots = regexp.MustCompile(`^[0-9xX½¼¾./]+(?:\s*[-–—]\s*[0-9xX½¼¾./]+){2,3}$`)
	slotDash      = regexp.MustCompile(`\s*[-–—]\s*`)
	bareAmount    = regexp.MustCompile(`^[0-9½¼¾./]+$`)
	tabletWord    = regexp.MustCompile(`(?i)\btab(?:s|let|lets)?\b`)
	capsuleWord   = regexp.MustCompile(`(?i)\bcap(?:s|sule|sules)?\b`)
)

// humanAmount words the amount taken each time: "0-0-½" of a tablet is
// "½ tablet". A schedule whose amounts differ is kept as written.
func humanAmount(amount, rawName string) string {
	if scheduleSlots.MatchString(amount) {
		each := ""
		for _, slot := range slotDash.Split(amount, -1) {
			if slot == "0" || strings.EqualFold(slot, "x") {
				continue
			}
			if each != "" && slot != each {
				return amount
			}
			each = slot
		}
		amount = each
	}
	if !bareAmount.MatchString(amount) {
		return amount
	}
	unit := ""
	switch {
	case tabletWord.MatchString(rawName):
		unit = "tablet"
	case capsuleWord.MatchString(rawName):
		unit = "capsule"
	default:
		return amount + " each time"
	}
	if n, err := strconv.ParseFloat(amount, 64); err == nil && n > 1 {
		unit += "s"
	}
	return amount + " " + unit
}

func firstString(data map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if s, ok := data[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func formatNumber(v interface{}) string {
	switch n := v.(type) {
	case float64:
		return strconv.FormatFloat(n, 'f', -1, 64)
	case string:
		return n
	case int:
		return strconv.Itoa(n)
	}
	return ""
}

func formatAmount(value interface{}, unit string) string {
	n := formatNumber(value)
	if n == "" {
		return ""
	}
	if unit == "" {
		return n
	}
	return n + " " + unit
}

var everyNHours = regexp.MustCompile(`^Q(\d+)H$`)

var frequencies = map[string]string{
	"QD": "once daily", "DAILY": "once daily", "BID": "twice daily", "TID": "three times daily",
	"QID": "four times daily", "QHS": "at bedtime", "QAM": "in the morning", "PRN": "as needed",
	"WEEKLY": "once weekly", "QOD": "every other day",
}

func humanFrequency(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return ""
	}
	if s, ok := frequencies[code]; ok {
		return s
	}
	if m := everyNHours.FindStringSubmatch(code); m != nil {
		return "every " + m[1] + " hours"
	}
	return strings.ToLower(code)
}
