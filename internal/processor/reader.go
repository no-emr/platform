package processor

import (
	"context"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/fhir"
	"github.com/no-emr/platform/internal/hl7v2"
)

// Every source goes through one pipeline: classify, read, the wrong-person
// check, validation against the ontology, then commit. What differs by
// source type is the read step:
//
//   - A structured format (a FHIR bundle, an HL7 v2 message) is read by a
//     StructuredReader in code; the model is asked only for tags.
//   - Audio is turned into text by a Transcriber, then read by the model
//     like any other text.
//   - Everything else (photos, PDFs, text) is read by the model.
//
// Channels (a messaging bot, an interface engine, a scanner) are apps on the
// API: they post documents and never reach the processor.

// StructuredReader reads one structured format by code. It sets every
// fact's type, wording, polarity, status, dates, doses and values; the
// model adds tags only (design §4.3).
type StructuredReader interface {
	// Provenance names the code in each fact's extraction model, such as "code:fhir-r4"
	Provenance() string
	// Read maps a document to facts. It puts the patient's name, if the
	// source has one, only in DocumentPatientName.
	Read(data []byte) (*clinical.Extraction, error)
}

// Transcriber turns a voice note into text before extraction. The
// transcript is held in memory for the model call only; it is not stored.
type Transcriber interface {
	// Model names the speech model, for the facts' provenance
	Model() string
	Transcribe(ctx context.Context, tenantID string, audio []byte, mimeType string) (string, error)
}

type fhirReader struct{}

func (fhirReader) Provenance() string { return structuredModel }

func (fhirReader) Read(data []byte) (*clinical.Extraction, error) {
	m, err := fhir.Map(data)
	if err != nil {
		return nil, err
	}
	return m.Extraction, nil
}

type hl7Reader struct{}

func (hl7Reader) Provenance() string { return hl7v2.Provenance }

func (hl7Reader) Read(data []byte) (*clinical.Extraction, error) {
	m, err := hl7v2.Map(data)
	if err != nil {
		return nil, err
	}
	return m.Extraction, nil
}

// defaultReaders are the structured formats read by code, by source type
func defaultReaders() map[string]StructuredReader {
	return map[string]StructuredReader{
		clinical.SourceFHIRBundle: fhirReader{},
		clinical.SourceHL7v2:      hl7Reader{},
	}
}

// WithReader reads sourceType with r instead of the model, or replaces the
// reader for a built-in structured format
func (d *DocumentProcessor) WithReader(sourceType string, r StructuredReader) *DocumentProcessor {
	d.readers[sourceType] = r
	return d
}

// WithTranscriber turns voice notes into text with t. Without one, a voice
// note fails with a recorded reason and no model call.
func (d *DocumentProcessor) WithTranscriber(t Transcriber) *DocumentProcessor {
	d.transcriber = t
	return d
}
