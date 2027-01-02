package clinical

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Source types the extraction prompts produce
const (
	SourcePrescriptionImage = "prescription_image"
	SourceClinicalNote      = "clinical_note"
	SourceLabPDF            = "lab_pdf"
	SourceVoiceNote         = "voice_note"
	SourceUserText          = "user_text"
	SourceFHIRBundle        = "fhir_bundle"
	SourceHL7v2             = "hl7v2"
	SourceUnknown           = "unknown"
)

// sourceTypeAliases maps alternate spellings models produce to canonical source types
var sourceTypeAliases = map[string]string{
	"lab_report":   SourceLabPDF,
	"lab":          SourceLabPDF,
	"prescription": SourcePrescriptionImage,
}

// NormalizeSourceType returns the canonical source type for s
func NormalizeSourceType(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if canonical, ok := sourceTypeAliases[s]; ok {
		return canonical
	}
	switch s {
	case SourcePrescriptionImage, SourceClinicalNote, SourceLabPDF, SourceVoiceNote, SourceUserText, SourceFHIRBundle, SourceHL7v2:
		return s
	}
	return SourceUnknown
}

// Extraction is the model output schema from
// prompts/extraction/base.md §1.3
type Extraction struct {
	ExtractionID        string `json:"extraction_id,omitempty"`
	SourceType          string `json:"source_type"`
	ExtractionTimestamp string `json:"extraction_timestamp,omitempty"`
	// DocumentDate is the date printed on the document (YYYY-MM-DD); facts without
	// a date of their own take it as clinical time
	DocumentDate string  `json:"document_date,omitempty"`
	Facts        []Fact  `json:"facts"`
	TextChunks   []Chunk `json:"text_chunks,omitempty"`
	Notes        string  `json:"extraction_notes,omitempty"`
	// DocumentPatientName is the patient's name as printed, for the
	// wrong-person check only: it is compared with the record and never
	// stored as a fact or logged
	DocumentPatientName string `json:"document_patient_name,omitempty"`
}

// Fact is one extracted clinical observation (an Atomic Clinical Note)
type Fact struct {
	// ID is unique within one extraction (e.g. "acn_med_001"); links refer to it
	ID       string `json:"id,omitempty"`
	FactType string `json:"fact_type"`
	RawName  string `json:"raw_name"`
	// Assertion is the polarity: present, absent, possible or unknown (required;
	// derived from ASSERT_* tags only when omitted)
	Assertion string `json:"assertion,omitempty"`
	// Subject is patient (default) or family
	Subject string `json:"subject,omitempty"`
	// Status is the clinical status of medications, conditions and allergies
	Status     string                 `json:"status,omitempty"`
	Data       map[string]interface{} `json:"data,omitempty"`
	Tags       []string               `json:"tags"`
	Confidence float64                `json:"confidence"`
	// Links are edges from this fact to another fact in the same extraction
	// (by id) or to an existing record fact (by its rec_N ref)
	Links []FactLink `json:"links,omitempty"`
}

// FactLink is "this fact <relationship> target"
type FactLink struct {
	Target       string  `json:"target"`
	Relationship string  `json:"relationship"`
	Rationale    string  `json:"rationale,omitempty"`
	Confidence   float64 `json:"confidence,omitempty"`
}

// Chunk is a verbatim span of source text
type Chunk struct {
	RawText   string   `json:"raw_text"`
	Tags      []string `json:"tags,omitempty"`
	ChunkType string   `json:"chunk_type,omitempty"`
}

// ParseExtraction decodes the first JSON object in raw. It tolerates leading
// prose, markdown code fences, and trailing text after the object.
func ParseExtraction(raw []byte) (*Extraction, error) {
	start := bytes.IndexByte(raw, '{')
	if start < 0 {
		return nil, fmt.Errorf("extraction: no JSON object in model output")
	}

	dec := json.NewDecoder(bytes.NewReader(raw[start:]))
	var ex Extraction
	if err := dec.Decode(&ex); err != nil {
		return nil, fmt.Errorf("extraction: decode JSON: %w", err)
	}
	if ex.Facts == nil {
		ex.Facts = []Fact{}
	}
	ex.SourceType = NormalizeSourceType(ex.SourceType)
	for i := range ex.Facts {
		ex.Facts[i].FactType = strings.TrimSpace(ex.Facts[i].FactType)
		ex.Facts[i].RawName = strings.TrimSpace(ex.Facts[i].RawName)
		ex.Facts[i].ID = strings.TrimSpace(ex.Facts[i].ID)
	}
	ex.DocumentDate = strings.TrimSpace(ex.DocumentDate)
	return &ex, nil
}

// externalCodeKeys are data fields that carry standard terminology codes. The free
// systems (ATC, ICD-11, ICD-10, LOINC) are preferred; licensed ones are kept when a
// source already has them.
var externalCodeKeys = []string{"atc", "icd11", "icd10", "loinc", "snomed", "rxnorm", "cvx", "cpt", "ndc"}

// ExternalCodes returns standard codes present in the fact's data
func (f *Fact) ExternalCodes() map[string]string {
	codes := make(map[string]string)
	for _, key := range externalCodeKeys {
		switch v := f.Data[key].(type) {
		case string:
			if v = strings.TrimSpace(v); v != "" {
				codes[key] = v
			}
		case float64:
			codes[key] = fmt.Sprintf("%g", v)
		}
	}
	return codes
}

// clinicalTimeKeys are data fields holding when the fact happened, in priority order
var clinicalTimeKeys = []string{
	"date_administered", "collection_date", "measurement_time", "procedure_date",
	"encounter_date", "start_date", "onset_date", "date",
}

// parseClinicalDate parses a date or timestamp in one of the accepted layouts
func parseClinicalDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

var timeLayouts = []string{
	time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02 15:04",
	"2006-01-02", "01/02/2006", "1/2/2006", "2006-01",
}

// ClinicalTime returns when the fact happened and where that time came from:
// a date in the fact's data (stated), else the document date (document), else
// fallback, the time the source was received (received).
func (f *Fact) ClinicalTime(documentDate string, fallback time.Time) (time.Time, string) {
	if t, ok := f.StatedTime(); ok {
		return t, TSStated
	}
	if t, ok := parseClinicalDate(documentDate); ok && documentDate != "" {
		return t, TSDocument
	}
	return fallback.UTC(), TSReceived
}

// StatedTime returns the first parseable date in the fact's data
func (f *Fact) StatedTime() (time.Time, bool) {
	for _, key := range clinicalTimeKeys {
		if s, ok := f.Data[key].(string); ok && strings.TrimSpace(s) != "" {
			if t, ok := parseClinicalDate(s); ok {
				return t, true
			}
		}
	}
	return time.Time{}, false
}
