package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/hl7v2"
	"github.com/no-emr/platform/internal/inbox"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/models"
)

// apiChannel is the channel type recorded for sources ingested through this API
const apiChannel models.ChannelType = "api"

// documentHints are the accepted document_type values for uploads
var documentHints = map[string]bool{
	clinical.SourcePrescriptionImage: true, clinical.SourceLabPDF: true, clinical.SourceClinicalNote: true,
	clinical.SourceVoiceNote: true, clinical.SourceFHIRBundle: true, clinical.SourceHL7v2: true,
}

// IdentifierRequest is one patient identifier
type IdentifierRequest struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// PatientRequest finds or creates a patient
type PatientRequest struct {
	Identifiers []IdentifierRequest `json:"identifiers"`
	DateOfBirth string              `json:"date_of_birth,omitempty"`
	Sex         string              `json:"sex,omitempty"`
}

// validate checks a patient request before anything is written
func (r PatientRequest) validate() error {
	if len(r.Identifiers) == 0 {
		return errors.New("at least one identifier {kind, value} is required")
	}
	if r.DateOfBirth != "" {
		if _, err := time.Parse("2006-01-02", r.DateOfBirth); err != nil {
			return errors.New("date_of_birth must be YYYY-MM-DD")
		}
	}
	switch r.Sex {
	case "", "female", "male", "other", "unknown":
	default:
		return errors.New("sex must be female, male, other or unknown")
	}
	for _, id := range r.Identifiers {
		if _, err := clinical.NormalizeIdentifier(id.Kind, id.Value); err != nil {
			return err
		}
	}
	return nil
}

// identifierConflict is an identifier that belongs to another patient
type identifierConflict struct {
	kind      string
	patientID string
}

func (e *identifierConflict) Error() string {
	return e.kind + " identifier belongs to another patient"
}

// savePatient resolves or creates the patient of a validated request and adds
// its other identifiers and demographics
func (s *Server) savePatient(ctx context.Context, tenantID string, req PatientRequest) (string, bool, error) {
	first := req.Identifiers[0]
	patientID, created, err := s.deps.Patients.ResolveByIdentifier(ctx, tenantID, first.Kind, first.Value)
	if err != nil {
		return "", false, err
	}
	for _, id := range req.Identifiers[1:] {
		if err := s.deps.Patients.AddIdentifier(ctx, tenantID, patientID, id.Kind, id.Value); err != nil {
			if errors.Is(err, clinical.ErrIdentifierOwned) {
				return "", false, &identifierConflict{kind: id.Kind, patientID: patientID}
			}
			return "", false, err
		}
	}
	if err := s.deps.Patients.SetDemographics(ctx, tenantID, patientID, req.DateOfBirth, req.Sex); err != nil {
		return "", false, err
	}
	return patientID, created, nil
}

// patientError writes the response for a savePatient error
func patientError(c *gin.Context, err error) {
	var conflict *identifierConflict
	switch {
	case errors.As(err, &conflict):
		abort(c, http.StatusConflict, "IDENTIFIER_CONFLICT", conflict.Error(), map[string]interface{}{"patient_id": conflict.patientID})
	case errors.Is(err, clinical.ErrPatientLimit):
		abort(c, http.StatusConflict, "PATIENT_LIMIT", "this is an individual record and already holds its owner", nil)
	default:
		internalError(c, err)
	}
}

func (s *Server) upsertPatient(c *gin.Context) {
	var req PatientRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body", nil)
		return
	}
	if err := req.validate(); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error(), nil)
		return
	}
	patientID, created, err := s.savePatient(c.Request.Context(), caller(c).TenantID, req)
	if err != nil {
		patientError(c, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	c.JSON(status, gin.H{"patient_id": patientID, "created": created})
}

// upload is a validated document upload
type upload struct {
	data         []byte
	mimeType     string
	documentType string
	note         string
	clientRef    string
	sender       string
}

// uploadDocument accepts a file (multipart field "file", or the raw request
// body) and queues it for extraction. Optional: document_type, note,
// client_ref (returned in the extraction.completed event), Idempotency-Key header.
func (s *Server) uploadDocument(c *gin.Context) {
	patientID := decision(c).PatientID
	ctx := c.Request.Context()
	tenantID := decision(c).TenantID

	up, err := s.readUpload(c)
	if err != nil {
		abort(c, http.StatusBadRequest, "INVALID_DOCUMENT", err.Error(), nil)
		return
	}

	channelMessageID := uuid.New().String()
	if key := strings.TrimSpace(c.GetHeader("Idempotency-Key")); key != "" {
		if len(key) > 200 {
			abort(c, http.StatusBadRequest, "INVALID_REQUEST", "Idempotency-Key too long", nil)
			return
		}
		channelMessageID = "idem:" + key
		existing, err := s.deps.Sources.FindByChannelMessage(ctx, tenantID, apiChannel, channelMessageID)
		if err != nil {
			internalError(c, err)
			return
		}
		if existing != nil {
			s.duplicateUpload(c, existing, up)
			return
		}
	}

	// People and their apps are the owner's senders. A key the host issued is
	// verified, unless it forwards a file from someone it does not know.
	sender := ingest.SenderOf(caller(c).ActorID)
	if up.sender == ingest.SenderUnknown {
		if sender == ingest.SenderOwner {
			abort(c, http.StatusBadRequest, "INVALID_DOCUMENT", "sender is set only by system keys forwarding a file from an unknown sender", nil)
			return
		}
		sender = ingest.SenderUnknown
	}

	sourceID := uuid.New().String()
	uri, err := s.deps.Artifacts.Put(ctx, tenantID, sourceID, up.data, up.mimeType)
	if err != nil {
		internalError(c, err)
		return
	}
	src := ingest.NewSource(sourceID, tenantID, apiChannel, channelMessageID, up.mimeType, uri, up.data)
	src.PatientID = patientID
	src.Sender = sender
	if sender == ingest.SenderUnknown {
		// Held: stored encrypted, not read by a model until the owner accepts it
		src.HoldReason = inbox.ReasonUnknownSender
	}
	src.Metadata = map[string]interface{}{"recorded_by": caller(c).ActorID, "document_type_hint": up.documentType}
	if up.clientRef != "" {
		src.Metadata["client_ref"] = up.clientRef
	}
	recorded, err := s.deps.Sources.CreateSource(ctx, src)
	if err != nil {
		internalError(c, err)
		return
	}
	if recorded != sourceID {
		existing, err := s.deps.Sources.GetSource(ctx, tenantID, recorded)
		if err != nil {
			internalError(c, err)
			return
		}
		s.duplicateUpload(c, existing, up)
		return
	}

	if src.HoldReason != "" {
		logger.InfoCtx(ctx, "document held", zap.String("tenant_id", tenantID), zap.String("source_id", sourceID), zap.String("reason", src.HoldReason))
		c.JSON(http.StatusAccepted, gin.H{"source_id": sourceID, "status": ingest.StatusHeld})
		return
	}
	if err := s.queue(ctx, src, up.documentType, up.note, up.clientRef, false); err != nil {
		internalError(c, err)
		return
	}
	logger.InfoCtx(ctx, "document queued", zap.String("tenant_id", tenantID), zap.String("source_id", sourceID),
		zap.String("mime_type", up.mimeType), zap.Int("size_bytes", len(up.data)))
	c.JSON(http.StatusAccepted, gin.H{"source_id": sourceID, "status": ingest.StatusPending})
}

// duplicateUpload answers a repeated upload (same Idempotency-Key). A source
// still pending is queued again: the first request may have stored it and
// failed before queuing. The processor's claim makes a second job harmless.
func (s *Server) duplicateUpload(c *gin.Context, existing *ingest.Source, up *upload) {
	if existing.ProcessingStatus == ingest.StatusPending {
		clientRef, _ := existing.Metadata["client_ref"].(string)
		hint, _ := existing.Metadata["document_type_hint"].(string)
		if err := s.queue(c.Request.Context(), *existing, hint, up.note, clientRef, false); err != nil {
			internalError(c, err)
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"source_id": existing.ID, "status": existing.ProcessingStatus, "duplicate": true})
}

// queue publishes the extraction job for a stored source
func (s *Server) queue(ctx context.Context, src ingest.Source, documentType, note, clientRef string, nameConfirmed bool) error {
	job := &models.DocumentJob{
		NameConfirmed: nameConfirmed,
		TenantID:      src.TenantID,
		PatientID:     src.PatientID,
		SourceID:      src.ID,
		MimeType:      src.MimeType,
		SizeBytes:     src.SizeBytes,
		DocumentType:  documentType,
		Note:          note,
		ClientRef:     clientRef,
		ReceivedAt:    src.ReceivedAt,
	}
	payload, err := job.ToJSON()
	if err != nil {
		return err
	}
	if err := s.deps.Producer.Publish(ctx, bus.TopicProcessing, []byte(src.ID), payload); err != nil {
		return fmt.Errorf("queue document: %w", err)
	}
	return nil
}

// readUpload reads and validates the document and its options
func (s *Server) readUpload(c *gin.Context) (*upload, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, s.deps.MaxUploadBytes+1<<20)
	documentType := c.Query("document_type")
	note := c.Query("note")
	clientRef := c.Query("client_ref")
	sender := c.Query("sender")

	var data []byte
	var mimeType string
	contentType, _, _ := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if contentType == "multipart/form-data" {
		fh, err := c.FormFile("file")
		if err != nil {
			return nil, fmt.Errorf("multipart field \"file\" is required")
		}
		if v := c.PostForm("document_type"); v != "" {
			documentType = v
		}
		if v := c.PostForm("note"); v != "" {
			note = v
		}
		if v := c.PostForm("client_ref"); v != "" {
			clientRef = v
		}
		if v := c.PostForm("sender"); v != "" {
			sender = v
		}
		f, err := fh.Open()
		if err != nil {
			return nil, fmt.Errorf("cannot read file")
		}
		defer f.Close()
		data, err = io.ReadAll(io.LimitReader(f, s.deps.MaxUploadBytes+1))
		if err != nil {
			return nil, fmt.Errorf("cannot read file")
		}
		mimeType, _, _ = mime.ParseMediaType(fh.Header.Get("Content-Type"))
	} else {
		var err error
		data, err = io.ReadAll(io.LimitReader(c.Request.Body, s.deps.MaxUploadBytes+1))
		if err != nil {
			return nil, fmt.Errorf("cannot read body")
		}
		mimeType = contentType
	}

	if len(data) == 0 {
		return nil, fmt.Errorf("empty document")
	}
	if int64(len(data)) > s.deps.MaxUploadBytes {
		return nil, fmt.Errorf("document exceeds %d bytes", s.deps.MaxUploadBytes)
	}
	if mimeType == "" || mimeType == "application/octet-stream" {
		mimeType, _, _ = mime.ParseMediaType(http.DetectContentType(data))
	}
	if !acceptedMIME(mimeType) {
		return nil, fmt.Errorf("unsupported content type %q (images, PDF, audio, JSON, HL7 v2 or plain text)", mimeType)
	}
	if documentType != "" && !documentHints[documentType] {
		return nil, fmt.Errorf("document_type must be one of prescription_image, lab_pdf, clinical_note, voice_note, fhir_bundle")
	}
	if len(note) > 2000 {
		return nil, fmt.Errorf("note exceeds 2000 characters")
	}
	if len(clientRef) > 200 {
		return nil, fmt.Errorf("client_ref exceeds 200 characters")
	}
	if sender != "" && sender != ingest.SenderUnknown {
		return nil, fmt.Errorf("sender may only be set to unknown")
	}
	return &upload{data: data, mimeType: mimeType, documentType: documentType, note: note, clientRef: clientRef, sender: sender}, nil
}

func acceptedMIME(m string) bool {
	return strings.HasPrefix(m, "image/") || strings.HasPrefix(m, "audio/") || m == "application/pdf" ||
		m == "application/json" || m == "application/fhir+json" || m == "text/plain" || hl7v2.IsMIME(m)
}

// FactsRequest submits structured canonical facts
type FactsRequest struct {
	Facts []clinical.Fact `json:"facts"`
	Label string          `json:"label,omitempty"`
}

func (s *Server) recordFacts(c *gin.Context) {
	patientID := decision(c).PatientID
	var req FactsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body", nil)
		return
	}
	key := c.GetHeader("Idempotency-Key")
	result, err := s.deps.Writer.RecordFacts(c.Request.Context(), decision(c).TenantID, patientID, restActor(c), ingest.DocAPIEntry, req.Label, key, req.Facts)
	if err != nil {
		var verr *ingest.ValidationError
		switch {
		case errors.As(err, &verr):
			details := map[string]interface{}{"problems": verr.Problems}
			if len(verr.UnknownTags) > 0 {
				details["unknown_tags"] = verr.UnknownTags
				details["suggestions"] = verr.Suggestions
			}
			if len(verr.UnknownLinks) > 0 {
				details["unknown_link_types"] = verr.UnknownLinks
			}
			if len(verr.ReviewReasons) > 0 {
				details["safety_rules"] = verr.ReviewReasons
			}
			abort(c, http.StatusUnprocessableEntity, "INVALID_FACTS", "facts failed validation; nothing was stored", details)
		case errors.Is(err, ingest.ErrConflict):
			abort(c, http.StatusConflict, "IDEMPOTENCY_CONFLICT", err.Error(), nil)
		default:
			internalError(c, err)
		}
		return
	}
	status := http.StatusCreated
	if result.Replayed {
		status = http.StatusOK
	}
	c.JSON(status, result)
}

func (s *Server) getDocument(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID := decision(c).TenantID
	src, ok := s.patientSource(c)
	if !ok {
		return
	}
	sourceID := src.ID
	extraction, err := s.deps.Sources.LatestExtraction(ctx, tenantID, sourceID)
	if err != nil {
		internalError(c, err)
		return
	}
	resp := gin.H{
		"source_id": src.ID, "patient_id": src.PatientID, "document_type": src.DocumentType,
		"status": src.ProcessingStatus, "mime_type": src.MimeType, "size_bytes": src.SizeBytes, "has_original": ingest.HasOriginal(src.StorageURI),
		"received_at": src.ReceivedAt, "extraction": extraction,
	}
	if ref, _ := src.Metadata["client_ref"].(string); ref != "" {
		resp["client_ref"] = ref
	}
	sourceType := src.DocumentType
	if extraction != nil && extraction.SourceType != "" {
		sourceType = extraction.SourceType
	}
	switch {
	case src.ProcessingStatus == ingest.StatusCompleted && src.PatientID != "":
		facts, total, err := s.deps.Facts.QueryFacts(ctx, clinical.FactQuery{TenantID: tenantID, PatientID: src.PatientID,
			SourceID: sourceID, OrderBy: "ts ASC", Limit: 500, IncludeNegated: true, IncludeSuperseded: true})
		if err != nil {
			internalError(c, err)
			return
		}
		rejected := 0
		if extraction != nil {
			rejected = extraction.RejectedFacts
		}
		resp["facts"] = facts
		resp["facts_total"] = total
		resp["summary"] = clinical.DocumentSummary(sourceType, facts, rejected)
	case src.ProcessingStatus == ingest.StatusFailed:
		resp["summary"] = clinical.FailedDocumentSummary(sourceType)
	}
	c.JSON(http.StatusOK, resp)
}
