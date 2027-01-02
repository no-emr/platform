package processor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/hl7v2"
	"github.com/no-emr/platform/internal/inbox"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/pkg/ai"
	"github.com/no-emr/platform/pkg/events"
	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/models"
)

// PipelineVersion is stamped on every stored fact
const PipelineVersion = "noemr-extract-1"

// extractionMaxTokens bounds the JSON extraction output. A fact takes about 250
// tokens, so this is some 60 facts; a longer answer is cut off and the document
// fails. AI_TIMEOUT must leave time to write this much.
const extractionMaxTokens = 16384

// classifyMaxTokens leaves room for the model's reasoning, which counts as
// output: with room for the label only, the answer is cut off before it
const classifyMaxTokens = 1024

// SourceStore is the subset of ingest.Store the document flow needs
type SourceStore interface {
	StartProcessing(ctx context.Context, tenantID, sourceID, patientID, documentType string) error
	RecordFailure(ctx context.Context, l ingest.ExtractionLog) error
	LatestExtraction(ctx context.Context, tenantID, sourceID string) (*ingest.ExtractionSummary, error)
}

// ExtractionWriter commits an extraction: log, facts, links and source status
// in one transaction, returning the stored fact IDs
type ExtractionWriter interface {
	Commit(ctx context.Context, log ingest.ExtractionLog, outcome clinical.Outcome) ([]string, error)
}

// NameCheck holds documents whose name does not match the record (implemented by inbox.Service)
type NameCheck interface {
	RecordName(ctx context.Context, tenantID, patientID string) (string, error)
	Hold(ctx context.Context, tenantID, sourceID, reason string) error
}

// WithNameCheck enables the wrong-person check
func (d *DocumentProcessor) WithNameCheck(n NameCheck) *DocumentProcessor {
	d.names = n
	return d
}

// Result is the outcome of extracting one document
type Result struct {
	// SourceType is the document type used for extraction
	SourceType string
	// Status is events.StatusCompleted, StatusPartial or StatusFailed
	Status         string
	FactsExtracted int
	FactsStored    int
	FactIDs        []string
	LinksStored    int
	NeedsReview    int
	// Replayed: the document had already been processed; nothing was stored now
	Replayed bool
	// Extraction is the parsed model output; nil when extraction failed
	Extraction *clinical.Extraction
}

// RecordReader loads the patient's current record for linking new facts to it
type RecordReader interface {
	CurrentMedications(ctx context.Context, tenantID, patientID string) ([]clinical.StoredFact, error)
	ActiveConditions(ctx context.Context, tenantID, patientID string) ([]clinical.StoredFact, error)
	Allergies(ctx context.Context, tenantID, patientID string) ([]clinical.StoredFact, error)
	QueryFacts(ctx context.Context, q clinical.FactQuery) ([]clinical.StoredFact, int, error)
}

// recordContextLimit caps how many existing facts are offered as link targets
const recordContextLimit = 60

// recordContext lists the patient's current record as rec_N references. The
// text goes in the user message (not the cached system prompt).
func (d *DocumentProcessor) recordContext(ctx context.Context, tenantID, patientID string) (string, map[string]clinical.ExistingRef) {
	if d.record == nil || patientID == "" {
		return "", nil
	}
	var facts []clinical.StoredFact
	seen := map[string]bool{}
	add := func(list []clinical.StoredFact, err error) {
		if err != nil {
			logger.WarnCtx(ctx, "failed to load record context", zap.String("tenant_id", tenantID), zap.Error(err))
			return
		}
		for _, f := range list {
			if !seen[f.FactID] && len(facts) < recordContextLimit {
				seen[f.FactID] = true
				facts = append(facts, f)
			}
		}
	}
	add(d.record.CurrentMedications(ctx, tenantID, patientID))
	add(d.record.ActiveConditions(ctx, tenantID, patientID))
	add(d.record.Allergies(ctx, tenantID, patientID))
	since := time.Now().AddDate(0, 0, -180)
	recent, _, err := d.record.QueryFacts(ctx, clinical.FactQuery{TenantID: tenantID, PatientID: patientID,
		FactTypes: []string{"FACT_LAB", "FACT_VITAL", "FACT_PROCEDURE", "FACT_IMAGING_REPORT"}, Start: &since, Limit: 30})
	add(recent, err)
	if len(facts) == 0 {
		return "", nil
	}

	refs := make(map[string]clinical.ExistingRef, len(facts))
	var b strings.Builder
	b.WriteString("EXISTING RECORD (link new facts to these with their rec_N id when the document relates to them; do not re-extract them):\n")
	for i, f := range facts {
		ref := fmt.Sprintf("rec_%d", i+1)
		refs[ref] = clinical.ExistingRef{FactID: f.FactID, FactType: f.FactType}
		fmt.Fprintf(&b, "- %s | %s | %s | %s\n", ref, f.FactType, f.TS.UTC().Format("2006-01-02"), f.RawName)
	}
	return b.String(), refs
}

// DocumentProcessor turns a stored document into validated, persisted facts
type DocumentProcessor struct {
	record   RecordReader
	provider ai.Provider
	ontology *clinical.Ontology
	prompts  *PromptLibrary
	sources  SourceStore
	writer   ExtractionWriter
	names    NameCheck
	// readers read structured formats by code, by source type (reader.go)
	readers     map[string]StructuredReader
	transcriber Transcriber
}

// NewDocumentProcessor creates a document processor. record may be nil (no
// links to earlier facts).
func NewDocumentProcessor(provider ai.Provider, ontology *clinical.Ontology, prompts *PromptLibrary, sources SourceStore, writer ExtractionWriter, record RecordReader) *DocumentProcessor {
	return &DocumentProcessor{
		record:   record,
		provider: provider,
		ontology: ontology,
		prompts:  prompts,
		sources:  sources,
		writer:   writer,
		readers:  defaultReaders(),
	}
}

// Process extracts facts from a stored document. It returns an error only
// for failures worth retrying (storage, a document another worker holds);
// an unreadable document or a failed model call is recorded and returned as
// a failed Result.
func (d *DocumentProcessor) Process(ctx context.Context, job *models.DocumentJob, data []byte) (*Result, error) {
	startedAt := time.Now().UTC()

	sourceType := d.classify(ctx, job, data)
	if err := d.sources.StartProcessing(ctx, job.TenantID, job.SourceID, job.PatientID, sourceType); err != nil {
		if errors.Is(err, ingest.ErrAlreadyProcessed) {
			// A redelivered job: the facts are stored. Report the earlier outcome again.
			logger.InfoCtx(ctx, "document already processed", zap.String("tenant_id", job.TenantID), zap.String("source_id", job.SourceID))
			return d.replayed(ctx, job, sourceType)
		}
		if errors.Is(err, ingest.ErrHeld) {
			return nil, err
		}
		return nil, fmt.Errorf("start processing source: %w", err)
	}

	reader, structured := d.readers[sourceType]
	prompt := d.prompts.Get(sourceType)
	if structured {
		prompt = d.prompts.Tagging()
	}
	log := ingest.ExtractionLog{
		TenantID:        job.TenantID,
		SourceID:        job.SourceID,
		PatientID:       job.PatientID,
		StartedAt:       startedAt,
		SourceType:      sourceType,
		PromptVersion:   prompt.Version,
		OntologyVersion: d.ontology.Version,
	}

	var ex *clinical.Extraction
	var aiResp *ai.GenerateResponse
	var existingRefs map[string]clinical.ExistingRef
	factsModel := ""
	if structured {
		// Structured records are read by code; the model only adds tags (design §4.3)
		var ok bool
		if ex, aiResp, ok = d.readStructured(ctx, job, reader, data, prompt, &log); !ok {
			return failed(sourceType), nil
		}
		factsModel = reader.Provenance() + "; tags: " + aiResp.Model
	} else {
		input, mimeType := data, job.MimeType
		transcribed := ""
		if sourceType == clinical.SourceVoiceNote && strings.HasPrefix(strings.ToLower(mimeType), "audio/") {
			text, ok := d.transcribe(ctx, job, data, &log)
			if !ok {
				return failed(sourceType), nil
			}
			input, mimeType = text, "text/plain"
			transcribed = d.transcriber.Model()
			defer clear(input)
		}
		var ok bool
		if ex, aiResp, existingRefs, ok = d.extract(ctx, job, input, mimeType, prompt, &log); !ok {
			return failed(sourceType), nil
		}
		factsModel = aiResp.Model
		if transcribed != "" {
			factsModel += "; transcribed by " + transcribed
		}
	}
	ex.SourceType = sourceType

	// The wrong-person check: only the outcome is logged, never either name
	if d.names != nil && !job.NameConfirmed {
		recordName, err := d.names.RecordName(ctx, job.TenantID, job.PatientID)
		if err != nil {
			return nil, fmt.Errorf("read record name: %w", err)
		}
		if !inbox.NamesMatch(ex.DocumentPatientName, recordName) {
			if err := d.names.Hold(ctx, job.TenantID, job.SourceID, inbox.ReasonWrongPerson); err != nil {
				return nil, fmt.Errorf("hold document: %w", err)
			}
			logger.InfoCtx(ctx, "document held", zap.String("tenant_id", job.TenantID), zap.String("source_id", job.SourceID),
				zap.String("reason", inbox.ReasonWrongPerson))
			return &Result{SourceType: sourceType, Status: events.StatusHeld}, nil
		}
	}
	ex.DocumentPatientName = ""

	received := job.ReceivedAt
	if received.IsZero() {
		received = startedAt
	}
	outcome := clinical.Prepare(ex, d.ontology, clinical.PrepareOptions{
		ReceivedAt:      received,
		PipelineVersion: PipelineVersion,
		ExtractionModel: factsModel,
		ExistingRefs:    existingRefs,
		// Nobody can be asked for the missing detail now, so a person has to look
		ReviewUnknowns: true,
	})
	log.FactsExtracted = len(ex.Facts)
	log.FactsStored = len(outcome.Facts)
	log.RejectedFacts = outcome.RejectedFacts
	log.RejectedTags = outcome.RejectedTags
	log.LinksExtracted = outcome.LinksExtracted
	log.LinksStored = len(outcome.Links)
	log.RejectedLinkTypes = outcome.RejectedLinkTypes
	log.FactsNeedsReview = outcome.NeedsReview
	log.Summary = ex.Notes
	log.Status = events.StatusCompleted
	if outcome.RejectedFacts > 0 || len(outcome.RejectedTags) > 0 || outcome.RejectedLinks > 0 {
		log.Status = events.StatusPartial
	}
	log.CompletedAt = time.Now().UTC()

	factIDs, err := d.writer.Commit(ctx, log, outcome)
	if err != nil {
		log.ErrorMessage = "commit failed: " + err.Error()
		log.FactsStored = 0
		log.LinksStored = 0
		d.recordFailure(ctx, log)
		return nil, fmt.Errorf("commit extraction: %w", err)
	}

	logger.InfoCtx(ctx, "document extracted",
		zap.String("tenant_id", job.TenantID),
		zap.String("source_id", job.SourceID),
		zap.String("source_type", sourceType),
		zap.String("prompt_version", prompt.Version),
		zap.Int("facts_extracted", log.FactsExtracted),
		zap.Int("facts_stored", log.FactsStored),
		zap.Int("rejected_facts", log.RejectedFacts),
		zap.Int("facts_needs_review", outcome.NeedsReview),
		zap.Strings("rejected_tags", log.RejectedTags),
		zap.Int("links_stored", log.LinksStored),
		zap.Int("rejected_links", outcome.RejectedLinks),
		zap.Int("record_refs", len(existingRefs)),
		zap.Int("input_tokens", aiResp.InputTokens),
		zap.Int("output_tokens", aiResp.OutputTokens),
	)

	return &Result{
		SourceType:     sourceType,
		Status:         log.Status,
		FactsExtracted: log.FactsExtracted,
		FactsStored:    log.FactsStored,
		FactIDs:        factIDs,
		LinksStored:    log.LinksStored,
		NeedsReview:    outcome.NeedsReview,
		Extraction:     ex,
	}, nil
}

// extract asks the model to read a document. ok is false when the run failed
// and the failure was recorded.
func (d *DocumentProcessor) extract(ctx context.Context, job *models.DocumentJob, data []byte, mimeType string, prompt Prompt, log *ingest.ExtractionLog) (*clinical.Extraction, *ai.GenerateResponse, map[string]clinical.ExistingRef, bool) {
	recordText, existingRefs := d.recordContext(ctx, job.TenantID, job.PatientID)
	message := "Extract all clinical facts from the attached document as atomic, linked notes."
	if note := strings.TrimSpace(job.Note); note != "" {
		message += "\nThe sender wrote: " + note
	}
	if recordText != "" {
		message += "\n\n" + recordText
	}
	aiResp, err := d.provider.Generate(ctx, &ai.GenerateRequest{
		TenantID:     job.TenantID,
		MessageText:  message,
		Media:        []ai.Media{{Data: data, MimeType: mimeType}},
		SystemPrompt: prompt.Text,
		MaxTokens:    extractionMaxTokens,
		Temperature:  0,
		JSONOutput:   true,
	})
	if err != nil {
		log.ErrorMessage = "model call failed: " + err.Error()
		d.recordFailure(ctx, *log)
		logger.WarnCtx(ctx, "extraction model call failed", zap.String("tenant_id", job.TenantID),
			zap.String("source_id", job.SourceID), zap.Error(err))
		return nil, nil, nil, false
	}
	log.ExtractionModel = aiResp.Model
	log.TokensInput = aiResp.InputTokens
	log.TokensOutput = aiResp.OutputTokens
	log.RawOutput = []byte(aiResp.Text)

	ex, err := clinical.ParseExtraction([]byte(aiResp.Text))
	if err != nil {
		log.ErrorMessage = err.Error()
		if aiResp.Truncated {
			log.ErrorMessage = fmt.Sprintf("model answer cut off at %d tokens: %v", extractionMaxTokens, err)
		}
		d.recordFailure(ctx, *log)
		logger.WarnCtx(ctx, "extraction output was not valid JSON",
			zap.Bool("truncated", aiResp.Truncated),
			zap.String("tenant_id", job.TenantID),
			zap.String("source_id", job.SourceID),
			zap.Int("output_tokens", aiResp.OutputTokens),
		)
		return nil, nil, nil, false
	}
	return ex, aiResp, existingRefs, true
}

// transcribe turns a voice note into text. ok is false when it failed and
// the failure was recorded; the reason never carries the transcript.
func (d *DocumentProcessor) transcribe(ctx context.Context, job *models.DocumentJob, audio []byte, log *ingest.ExtractionLog) ([]byte, bool) {
	if d.transcriber == nil {
		log.ErrorMessage = "voice note: no transcriber configured (TRANSCRIBE_BASE_URL)"
		d.recordFailure(ctx, *log)
		return nil, false
	}
	text, err := d.transcriber.Transcribe(ctx, job.TenantID, audio, job.MimeType)
	if err != nil {
		log.ErrorMessage = "transcription failed: " + err.Error()
		d.recordFailure(ctx, *log)
		logger.WarnCtx(ctx, "transcription failed", zap.String("tenant_id", job.TenantID),
			zap.String("source_id", job.SourceID), zap.Error(err))
		return nil, false
	}
	if strings.TrimSpace(text) == "" {
		log.ErrorMessage = "transcription found no speech"
		d.recordFailure(ctx, *log)
		return nil, false
	}
	return []byte(text), true
}

// replayed reports the stored outcome of a document processed earlier
func (d *DocumentProcessor) replayed(ctx context.Context, job *models.DocumentJob, sourceType string) (*Result, error) {
	r := &Result{SourceType: sourceType, Status: events.StatusCompleted, Replayed: true}
	latest, err := d.sources.LatestExtraction(ctx, job.TenantID, job.SourceID)
	if err != nil {
		return nil, fmt.Errorf("read earlier extraction: %w", err)
	}
	if latest != nil {
		r.Status = latest.Status
		r.FactsExtracted = latest.FactsExtracted
		r.FactsStored = latest.FactsStored
		r.LinksStored = latest.LinksStored
		r.NeedsReview = latest.NeedsReview
		if latest.SourceType != "" {
			r.SourceType = latest.SourceType
		}
	}
	return r, nil
}

func failed(sourceType string) *Result {
	return &Result{SourceType: sourceType, Status: events.StatusFailed}
}

// classify picks the source type: by MIME type where unambiguous, otherwise a
// one-line model call, falling back to prescription
func (d *DocumentProcessor) classify(ctx context.Context, job *models.DocumentJob, data []byte) string {
	if hint := clinical.NormalizeSourceType(job.DocumentType); hint != clinical.SourceUnknown {
		return hint
	}
	mime := strings.ToLower(job.MimeType)
	switch {
	case strings.HasPrefix(mime, "audio/"):
		return clinical.SourceVoiceNote
	case mime == "application/json" || mime == "application/fhir+json":
		return clinical.SourceFHIRBundle
	case hl7v2.IsMIME(mime) || (mime == "text/plain" && hl7v2.Looks(data)):
		return clinical.SourceHL7v2
	}

	resp, err := d.provider.Generate(ctx, &ai.GenerateRequest{
		TenantID:     job.TenantID,
		MessageText:  "Which label describes the attached document? Answer with exactly one of: prescription_image, lab_pdf, clinical_note, unknown.",
		Media:        []ai.Media{{Data: data, MimeType: job.MimeType}},
		SystemPrompt: "You classify medical documents. Reply with a single label and nothing else.",
		MaxTokens:    classifyMaxTokens,
		LowEffort:    true,
		Temperature:  0,
	})
	if err != nil {
		logger.WarnCtx(ctx, "document classification failed, using prescription", zap.Error(err))
		return clinical.SourcePrescriptionImage
	}
	label := strings.ToLower(resp.Text)
	for _, candidate := range []string{clinical.SourceLabPDF, clinical.SourceClinicalNote, clinical.SourcePrescriptionImage} {
		if strings.Contains(label, candidate) {
			return candidate
		}
	}
	logger.WarnCtx(ctx, "document type not recognized, using prescription", zap.String("tenant_id", job.TenantID),
		zap.String("source_id", job.SourceID), zap.Bool("truncated", resp.Truncated), zap.Int("output_tokens", resp.OutputTokens))
	return clinical.SourcePrescriptionImage
}

func (d *DocumentProcessor) recordFailure(ctx context.Context, log ingest.ExtractionLog) {
	log.CompletedAt = time.Now().UTC()
	if err := d.sources.RecordFailure(ctx, log); err != nil {
		logger.ErrorCtx(ctx, "failed to record extraction failure",
			zap.String("tenant_id", log.TenantID),
			zap.String("source_id", log.SourceID),
			zap.Error(err),
		)
	}
}
