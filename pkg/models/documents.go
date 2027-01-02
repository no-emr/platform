package models

import (
	"encoding/json"
	"fmt"
	"time"
)

// ChannelType names how a source document reached the platform
// (source_document.channel_type): "api" for documents uploaded through the
// platform API, "api_entry"/"agent_entry" for structured writes. It is an
// opaque label; the platform gives it no meaning.
type ChannelType string

// DocumentJob asks the processor to extract facts from a stored source document.
// Published to: processing topic (by the platform API)
// Consumed by: processor
type DocumentJob struct {
	// TenantID owns the document
	TenantID string `json:"tenant_id"`

	// PatientID the document belongs to
	PatientID string `json:"patient_id"`

	// SourceID is the source_document id and the artifact's storage key
	SourceID string `json:"source_id"`

	// MimeType is the document's content type as uploaded
	MimeType string `json:"mime_type"`

	// SizeBytes is the stored document size
	SizeBytes int64 `json:"size_bytes"`

	// DocumentType is an optional hint (prescription_image, lab_pdf,
	// clinical_note, voice_note, fhir_bundle, hl7v2) that skips classification
	DocumentType string `json:"document_type,omitempty"`

	// Note is optional text sent with the document (a caption); it is given to
	// the model as context
	Note string `json:"note,omitempty"`

	// ClientRef is an opaque reference chosen by the uploading client. The
	// platform stores it and returns it in events about this document.
	ClientRef string `json:"client_ref,omitempty"`

	// ReceivedAt is when the platform accepted the document
	ReceivedAt time.Time `json:"received_at"`

	// NameConfirmed: the owner accepted this document for the record after
	// the wrong-person check held it, so the check is skipped
	NameConfirmed bool `json:"name_confirmed,omitempty"`
}

// ToJSON serializes the job
func (j *DocumentJob) ToJSON() ([]byte, error) {
	return json.Marshal(j)
}

// DocumentJobFromJSON deserializes a job
func DocumentJobFromJSON(data []byte) (*DocumentJob, error) {
	var j DocumentJob
	if err := json.Unmarshal(data, &j); err != nil {
		return nil, fmt.Errorf("failed to unmarshal document job: %w", err)
	}
	return &j, nil
}
