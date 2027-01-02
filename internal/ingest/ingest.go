// Package ingest records raw source documents and every extraction attempt
// made over them.
package ingest

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/models"
)

// Document types stored in source_document.document_type
const (
	DocPrescriptionImage = "prescription_image"
	DocClinicalNote      = "clinical_note"
	DocLabPDF            = "lab_pdf"
	DocVoiceNote         = "voice_note"
	DocUserText          = "user_text"
	DocFHIRBundle        = "fhir_bundle"
	DocHL7v2             = "hl7v2"
	DocAPIEntry          = "api_entry"
	DocAgentEntry        = "agent_entry"
	DocUnknown           = "unknown"
)

// Processing states stored in source_document.processing_status
const (
	StatusPending    = "pending"
	StatusProcessing = "processing"
	StatusCompleted  = "completed"
	StatusFailed     = "failed"
)

// ErrNotFound is returned when a source document does not exist for the tenant
var ErrNotFound = errors.New("ingest: source document not found")

// ErrAlreadyProcessed is returned by StartProcessing for a completed source:
// the bus redelivered a message that was already handled
var ErrAlreadyProcessed = errors.New("ingest: source document already processed")

// ErrHeld is returned by StartProcessing for a document in the inbox: it is
// not read until the owner accepts it
var ErrHeld = errors.New("ingest: source document is held")

// ErrProcessingInProgress is returned by StartProcessing while another worker
// holds the source's processing lease
var ErrProcessingInProgress = errors.New("ingest: source document is being processed")

// ProcessingLease is how long a processing claim blocks other workers. A claim
// older than this belongs to a crashed worker and can be taken over. It must
// exceed the longest time a handler may run (model call plus retries).
const ProcessingLease = 20 * time.Minute

// Source is a source_document row
type Source struct {
	ID               string
	TenantID         string
	PatientID        string
	ChannelType      models.ChannelType
	ChannelMessageID string
	DocumentType     string
	MimeType         string
	SizeBytes        int64
	StorageURI       string
	SHA256           string
	ReceivedAt       time.Time
	ProcessingStatus string
	Metadata         map[string]interface{}
	// Sender is SenderOwner, SenderVerified or SenderUnknown
	Sender string
	// HoldReason, when set, stores the document held: no job is queued until
	// the owner accepts it
	HoldReason string
}

// Sender labels on every document (design.md §4.1)
const (
	// SenderOwner is the owner or anyone they allow to add (a grant)
	SenderOwner = "owner"
	// SenderVerified is a sender the host checked: a system key it issued
	SenderVerified = "verified"
	// SenderUnknown is anyone else; their documents are held
	SenderUnknown = "unknown"
)

// SenderOf labels an actor: a signed-in principal holds a grant to the record
// (owner); a key or local session was issued by the host (verified)
func SenderOf(actorID string) string {
	if strings.HasPrefix(actorID, "principal:") {
		return SenderOwner
	}
	return SenderVerified
}

// StatusHeld is a document in the inbox
const StatusHeld = "held"

// NewSource builds a Source for bytes that were just written to storage
func NewSource(id, tenantID string, channelType models.ChannelType, channelMessageID, mimeType, storageURI string, data []byte) Source {
	sum := sha256.Sum256(data)
	return Source{
		ID:               id,
		TenantID:         tenantID,
		ChannelType:      channelType,
		ChannelMessageID: channelMessageID,
		DocumentType:     DocUnknown,
		MimeType:         mimeType,
		SizeBytes:        int64(len(data)),
		StorageURI:       storageURI,
		SHA256:           hex.EncodeToString(sum[:]),
		ReceivedAt:       time.Now().UTC(),
		ProcessingStatus: StatusPending,
	}
}

// ExtractionLog is one extraction attempt
type ExtractionLog struct {
	TenantID          string
	SourceID          string
	PatientID         string
	StartedAt         time.Time
	CompletedAt       time.Time
	Status            string // completed | partial | failed
	SourceType        string
	ExtractionModel   string
	PromptVersion     string
	OntologyVersion   string
	FactsExtracted    int
	FactsStored       int
	RejectedTags      []string
	RejectedFacts     int
	LinksExtracted    int
	LinksStored       int
	RejectedLinkTypes []string
	// FactsNeedsReview counts stored facts that failed a safety-critical rule
	FactsNeedsReview int
	TokensInput      int
	TokensOutput     int
	RawOutput        []byte // model output; stored as JSONB when valid JSON, else as text
	Summary          string
	ErrorMessage     string
	// PayloadEnc holds RawOutput and Summary encrypted with the tenant key (see SealPayload)
	PayloadEnc []byte
}

// Sealer encrypts extraction payloads (implemented by vault.Vault)
type Sealer interface {
	Seal(ctx context.Context, tenantID, purpose, recordID string, plaintext []byte) ([]byte, error)
}

// purposeExtraction matches vault.PurposeExtraction
const purposeExtraction = "extraction"

// PayloadRecord is the record ID an extraction payload is bound to. started_at
// is truncated to the microsecond precision PostgreSQL stores, so the ID can be
// rebuilt from the stored row.
func PayloadRecord(sourceID string, startedAt time.Time) string {
	return "extraction_log/" + sourceID + "/" + startedAt.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)
}

// SealPayload moves the model output and summary (patient data) into one
// encrypted payload. A nil sealer leaves the log unchanged.
func SealPayload(ctx context.Context, sealer Sealer, l ExtractionLog) (ExtractionLog, error) {
	l.StartedAt = l.StartedAt.UTC().Truncate(time.Microsecond)
	if sealer == nil || (len(l.RawOutput) == 0 && l.Summary == "") {
		return l, nil
	}
	plain, err := json.Marshal(map[string]string{"raw_output": string(l.RawOutput), "summary": l.Summary})
	if err != nil {
		return l, fmt.Errorf("encode extraction payload: %w", err)
	}
	l.PayloadEnc, err = sealer.Seal(ctx, l.TenantID, purposeExtraction, PayloadRecord(l.SourceID, l.StartedAt), plain)
	if err != nil {
		return l, fmt.Errorf("encrypt extraction payload: %w", err)
	}
	l.RawOutput, l.Summary = nil, ""
	return l, nil
}

// Store persists source documents and extraction logs
type Store struct {
	db     db.DB
	sealer Sealer
}

// WithSealer encrypts extraction payloads written by this store
func (s *Store) WithSealer(sealer Sealer) *Store {
	s.sealer = sealer
	return s
}

// NewStore creates an ingest store
func NewStore(database db.DB) *Store {
	return &Store{db: database}
}

// CreateSource inserts a source document. If the channel message was already
// recorded (a repeated delivery) the existing source ID is returned instead.
func (s *Store) CreateSource(ctx context.Context, src Source) (string, error) {
	metadata, err := json.Marshal(nonNil(src.Metadata))
	if err != nil {
		return "", fmt.Errorf("marshal metadata: %w", err)
	}
	status := defaultString(src.ProcessingStatus, StatusPending)
	if src.HoldReason != "" {
		status = StatusHeld
	}
	var id string
	err = s.db.WithTenant(ctx, src.TenantID, func(tx db.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO source_document (id, tenant_id, channel_type, channel_message_id, document_type, mime_type,
			                             size_bytes, storage_uri, sha256, received_at, processing_status, metadata, patient_id, sender)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, NULLIF($13, '')::uuid, NULLIF($14, ''))
			ON CONFLICT (tenant_id, channel_type, channel_message_id) DO NOTHING
			RETURNING id::text`,
			src.ID, src.TenantID, string(src.ChannelType), src.ChannelMessageID, defaultString(src.DocumentType, DocUnknown),
			src.MimeType, src.SizeBytes, src.StorageURI, src.SHA256, src.ReceivedAt,
			status, string(metadata), src.PatientID, src.Sender,
		).Scan(&id)
		if err == nil && src.HoldReason != "" {
			_, err = tx.Exec(ctx, `INSERT INTO document_hold (tenant_id, source_id, reason) VALUES ($1, $2, $3)`, src.TenantID, id, src.HoldReason)
			return err
		}
		if errors.Is(err, sql.ErrNoRows) {
			return tx.QueryRow(ctx, `
				SELECT id::text FROM source_document
				WHERE tenant_id = $1 AND channel_type = $2 AND channel_message_id = $3`,
				src.TenantID, string(src.ChannelType), src.ChannelMessageID,
			).Scan(&id)
		}
		return err
	})
	if err != nil {
		return "", fmt.Errorf("create source document: %w", err)
	}
	return id, nil
}

// GetSource reads a source document
func (s *Store) GetSource(ctx context.Context, tenantID, sourceID string) (*Source, error) {
	var src Source
	var patientID sql.NullString
	var channelType string
	var metadata []byte
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id::text, tenant_id::text, patient_id::text, channel_type, channel_message_id, document_type,
			       mime_type, size_bytes, storage_uri, sha256, received_at, processing_status, metadata
			FROM source_document WHERE tenant_id = $1 AND id = $2`, tenantID, sourceID,
		).Scan(&src.ID, &src.TenantID, &patientID, &channelType, &src.ChannelMessageID, &src.DocumentType,
			&src.MimeType, &src.SizeBytes, &src.StorageURI, &src.SHA256, &src.ReceivedAt, &src.ProcessingStatus, &metadata)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get source document: %w", err)
	}
	src.PatientID = patientID.String
	src.ChannelType = models.ChannelType(channelType)
	if err := json.Unmarshal(metadata, &src.Metadata); err != nil {
		return nil, fmt.Errorf("decode source metadata: %w", err)
	}
	return &src, nil
}

// StartProcessing claims the source for processing: it links the source to its
// patient, records the detected document type and marks it processing. Only a
// pending or failed source, or one whose processing lease expired, can be
// claimed; otherwise it returns ErrAlreadyProcessed or ErrProcessingInProgress.
func (s *Store) StartProcessing(ctx context.Context, tenantID, sourceID, patientID, documentType string) error {
	return s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		res, err := tx.Exec(ctx, `
			UPDATE source_document
			SET patient_id = COALESCE(patient_id, NULLIF($3, '')::uuid), document_type = $4,
			    processing_status = $5, processing_started_at = NOW()
			WHERE tenant_id = $1 AND id = $2
			  AND (processing_status IN ($6, $7)
			       OR (processing_status = $5 AND (processing_started_at IS NULL OR processing_started_at < NOW() - make_interval(secs => $8))))`,
			tenantID, sourceID, patientID, defaultString(documentType, DocUnknown), StatusProcessing,
			StatusPending, StatusFailed, ProcessingLease.Seconds())
		if err != nil {
			return fmt.Errorf("start processing source: %w", err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return nil
		}
		var status string
		err = tx.QueryRow(ctx, `SELECT processing_status FROM source_document WHERE tenant_id = $1 AND id = $2`, tenantID, sourceID).Scan(&status)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return fmt.Errorf("read source status: %w", err)
		case status == StatusCompleted:
			return ErrAlreadyProcessed
		case status == StatusHeld:
			return ErrHeld
		default:
			return ErrProcessingInProgress
		}
	})
}

// SetStatus updates processing_status inside a tenant-scoped transaction
func SetStatus(ctx context.Context, tx db.Tx, tenantID, sourceID, status string) error {
	_, err := tx.Exec(ctx, `UPDATE source_document SET processing_status = $3 WHERE tenant_id = $1 AND id = $2`,
		tenantID, sourceID, status)
	if err != nil {
		return fmt.Errorf("set source status: %w", err)
	}
	return nil
}

// InsertExtractionLog writes an extraction attempt inside a tenant-scoped transaction
func InsertExtractionLog(ctx context.Context, tx db.Tx, l ExtractionLog) error {
	var rawJSON, rawText interface{}
	if len(l.RawOutput) > 0 {
		if json.Valid(l.RawOutput) {
			rawJSON = string(l.RawOutput)
		} else {
			rawText = string(l.RawOutput)
		}
	}
	rejected := l.RejectedTags
	if rejected == nil {
		rejected = []string{}
	}
	rejectedLinkTypes := l.RejectedLinkTypes
	if rejectedLinkTypes == nil {
		rejectedLinkTypes = []string{}
	}
	completed := l.CompletedAt
	if completed.IsZero() {
		completed = time.Now().UTC()
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO extraction_log (tenant_id, source_id, patient_id, started_at, completed_at, status, source_type,
		                            extraction_model, prompt_version, ontology_version, facts_extracted, facts_stored,
		                            rejected_tags, rejected_facts, tokens_input, tokens_output, duration_ms,
		                            raw_output, raw_output_text, summary, error_message,
		                            links_extracted, links_stored, rejected_link_types, facts_needs_review, payload_enc)
		VALUES ($1, $2, NULLIF($3, '')::uuid, $4, $5, $6, NULLIF($7, ''), NULLIF($8, ''), NULLIF($9, ''), NULLIF($10, ''),
		        $11, $12, $13, $14, $15, $16, $17, $18::jsonb, $19, NULLIF($20, ''), NULLIF($21, ''), $22, $23, $24, $25, $26)`,
		l.TenantID, l.SourceID, l.PatientID, l.StartedAt, completed, l.Status, l.SourceType,
		l.ExtractionModel, l.PromptVersion, l.OntologyVersion, l.FactsExtracted, l.FactsStored,
		rejected, l.RejectedFacts, l.TokensInput, l.TokensOutput, completed.Sub(l.StartedAt).Milliseconds(),
		rawJSON, rawText, l.Summary, l.ErrorMessage, l.LinksExtracted, l.LinksStored, rejectedLinkTypes, l.FactsNeedsReview, l.PayloadEnc)
	if isForeignKeyViolation(err) {
		// The source (or its whole tenant) was deleted
		return fmt.Errorf("insert extraction log: %w", ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("insert extraction log: %w", err)
	}
	return nil
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

// RecordFailure writes a failed extraction log and marks the source failed in
// its own transaction, so failures are recorded even when the main write rolled back.
// It returns ErrNotFound when the source no longer exists.
func (s *Store) RecordFailure(ctx context.Context, l ExtractionLog) error {
	l.Status = "failed"
	l, err := SealPayload(ctx, s.sealer, l)
	if err != nil {
		return err
	}
	return s.db.WithTenant(ctx, l.TenantID, func(tx db.Tx) error {
		if err := InsertExtractionLog(ctx, tx, l); err != nil {
			return err
		}
		return SetStatus(ctx, tx, l.TenantID, l.SourceID, StatusFailed)
	})
}

func nonNil(m map[string]interface{}) map[string]interface{} {
	if m == nil {
		return map[string]interface{}{}
	}
	return m
}

func defaultString(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// ExtractionSummary is the latest extraction attempt for a source
type ExtractionSummary struct {
	Status         string     `json:"status"`
	SourceType     string     `json:"source_type,omitempty"`
	FactsExtracted int        `json:"facts_extracted"`
	FactsStored    int        `json:"facts_stored"`
	LinksStored    int        `json:"links_stored"`
	NeedsReview    int        `json:"facts_needs_review"`
	RejectedFacts  int        `json:"rejected_facts"`
	RejectedTags   []string   `json:"rejected_tags"`
	ErrorMessage   string     `json:"error,omitempty"`
	CompletedAt    *time.Time `json:"completed_at,omitempty"`
}

// LatestExtraction returns the most recent extraction_log row for a source, or nil
func (s *Store) LatestExtraction(ctx context.Context, tenantID, sourceID string) (*ExtractionSummary, error) {
	var e ExtractionSummary
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT status, COALESCE(source_type, ''), facts_extracted, facts_stored, links_stored, facts_needs_review, rejected_facts, rejected_tags,
			       COALESCE(error_message, ''), completed_at
			FROM extraction_log WHERE tenant_id = $1 AND source_id = $2
			ORDER BY started_at DESC LIMIT 1`, tenantID, sourceID,
		).Scan(&e.Status, &e.SourceType, &e.FactsExtracted, &e.FactsStored, &e.LinksStored, &e.NeedsReview, &e.RejectedFacts,
			typeMap.SQLScanner(&e.RejectedTags), &e.ErrorMessage, &e.CompletedAt)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("latest extraction: %w", err)
	}
	if e.ErrorMessage != "" {
		// Error text can echo model output; expose only that it failed
		e.ErrorMessage = "extraction failed"
	}
	return &e, nil
}

var typeMap = pgtype.NewMap()

// FindByChannelMessage returns the source recorded for a channel message, or nil
func (s *Store) FindByChannelMessage(ctx context.Context, tenantID string, channelType models.ChannelType, channelMessageID string) (*Source, error) {
	var id string
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT id::text FROM source_document WHERE tenant_id = $1 AND channel_type = $2 AND channel_message_id = $3`,
			tenantID, string(channelType), channelMessageID).Scan(&id)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find source: %w", err)
	}
	return s.GetSource(ctx, tenantID, id)
}

// DocumentInfo is a source document as listed
type DocumentInfo struct {
	SourceID     string    `json:"source_id"`
	DocumentType string    `json:"document_type"`
	Status       string    `json:"status"`
	MimeType     string    `json:"mime_type"`
	SizeBytes    int64     `json:"size_bytes"`
	ReceivedAt   time.Time `json:"received_at"`
	// HasOriginal is false for structured entries, which have no file
	HasOriginal bool   `json:"has_original"`
	ClientRef   string `json:"client_ref,omitempty"`
}

// ListSources returns a patient's source documents, newest first, and the total count
func (s *Store) ListSources(ctx context.Context, tenantID, patientID string, limit, offset int) ([]DocumentInfo, int, error) {
	out := []DocumentInfo{}
	total := 0
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM source_document WHERE tenant_id = $1 AND patient_id = $2`,
			tenantID, patientID).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT id::text, document_type, processing_status, mime_type, size_bytes, received_at, storage_uri,
			       COALESCE(metadata->>'client_ref', '')
			FROM source_document WHERE tenant_id = $1 AND patient_id = $2
			ORDER BY received_at DESC, id LIMIT $3 OFFSET $4`, tenantID, patientID, limit, offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d DocumentInfo
			var uri string
			if err := rows.Scan(&d.SourceID, &d.DocumentType, &d.Status, &d.MimeType, &d.SizeBytes, &d.ReceivedAt, &uri, &d.ClientRef); err != nil {
				return err
			}
			d.HasOriginal = HasOriginal(uri)
			out = append(out, d)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list source documents: %w", err)
	}
	return out, total, nil
}

// inlineStorage marks a structured entry: its request is kept in extraction_log, not as a file
const inlineStorage = "inline:"

// HasOriginal reports whether a source's storage URI points to a stored file
func HasOriginal(storageURI string) bool { return !strings.HasPrefix(storageURI, inlineStorage) }
