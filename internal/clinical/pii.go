package clinical

import (
	"regexp"
	"sort"
	"strings"
)

// Facts are keyed by a pseudonymous patient_id and must not carry direct
// identifiers: names, contact details and ID numbers belong to the encrypted
// source artifact and identity vault, not to the clinical store
// (docs/security/ENCRYPTION.md §4). Extraction drops identifying data fields and
// redacts identifying text; strict writes refuse both.

// identifyingFields are data keys that hold a person's identity or contact details
var identifyingFields = map[string]bool{
	"prescriber": true, "prescriber_name": true, "physician": true, "doctor": true, "provider": true,
	"provider_name": true, "clinician": true, "administrator": true, "ordering_provider": true, "signed_by": true,
	"patient_name": true, "name": true, "first_name": true, "last_name": true, "address": true,
	"phone": true, "phone_number": true, "mobile": true, "email": true, "mrn": true, "dob": true,
	"date_of_birth": true, "national_id": true, "aadhaar": true, "ssn": true, "insurance_id": true,
	"policy_number": true, "passport": true,
}

// redactedText replaces identifying text in raw_name and data values
const redactedText = "[redacted]"

var identifyingPatterns = []*regexp.Regexp{
	regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`),                                                                         // email
	regexp.MustCompile(`(?:\+|\b00)\d[\d \-]{7,}\d`),                                                                                             // international phone
	regexp.MustCompile(`\b\d{10,}\b`),                                                                                                            // long numbers: phones, MRNs, accession and ID numbers
	regexp.MustCompile(`\b(?:Dr|Mr|Mrs|Ms|Miss|Shri|Smt|Sri)\.?\s+[A-Z][a-z]+(?:\s+[A-Z][a-z]+)?`),                                               // titled names
	regexp.MustCompile(`(?i)\b(?:patient(?:'s)?\s+name|pt\s+name|dob|date\s+of\s+birth|mrn|address|aadhaar|ssn|mobile|phone)\s*[:#]\s*[^,;\n]*`), // labelled identifiers
}

// redactText replaces identifying text in s; it reports whether anything changed
func redactText(s string) (string, bool) {
	changed := false
	for _, p := range identifyingPatterns {
		if p.MatchString(s) {
			s = p.ReplaceAllString(s, redactedText)
			changed = true
		}
	}
	return s, changed
}

// minimize returns a copy of data without identifying fields and with identifying
// text redacted, the removed field names, and whether any text was redacted
func minimize(data map[string]interface{}) (map[string]interface{}, []string, bool) {
	if len(data) == 0 {
		return data, nil, false
	}
	out := make(map[string]interface{}, len(data))
	var removed []string
	redacted := false
	for k, v := range data {
		if identifyingFields[strings.ToLower(k)] {
			removed = append(removed, k)
			continue
		}
		out[k] = minimizeValue(v, &redacted)
	}
	sort.Strings(removed)
	return out, removed, redacted
}

func minimizeValue(v interface{}, redacted *bool) interface{} {
	switch t := v.(type) {
	case string:
		r, changed := redactText(t)
		*redacted = *redacted || changed
		return r
	case []interface{}:
		out := make([]interface{}, len(t))
		for i, item := range t {
			out[i] = minimizeValue(item, redacted)
		}
		return out
	case map[string]interface{}:
		inner, _, changed := minimize(t)
		*redacted = *redacted || changed
		return inner
	}
	return v
}
