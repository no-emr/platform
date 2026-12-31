// Package processor turns stored source documents into facts. It consumes
// models.DocumentJob from the processing topic, extracts (extract.go), and
// publishes an events.ExtractionCompleted on the events topic. It knows
// nothing about who sent the document or how they will be told.
package processor

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/events"
	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/models"
	"github.com/no-emr/platform/pkg/storage"
)

// Artifacts loads a source document's bytes (vault.ArtifactStore)
type Artifacts interface {
	Get(ctx context.Context, tenantID, sourceID string) ([]byte, error)
}

// Extractor extracts facts from one document (DocumentProcessor)
type Extractor interface {
	Process(ctx context.Context, job *models.DocumentJob, data []byte) (*Result, error)
}

// FailureRecorder records an extraction that never reached the model (ingest.Store)
type FailureRecorder interface {
	RecordFailure(ctx context.Context, l ingest.ExtractionLog) error
}

// errSourceDeleted: neither the document nor its record exists any more (its
// tenant was deleted), so there is nothing to process or report
var errSourceDeleted = errors.New("processor: source document deleted")

// Processor handles processing-topic messages
type Processor struct {
	artifacts Artifacts
	extractor Extractor
	failures  FailureRecorder
	publisher bus.Publisher
	topic     string
	now       func() time.Time
}

// New creates a processor publishing events to topic (bus.TopicEvents)
func New(artifacts Artifacts, extractor Extractor, failures FailureRecorder, publisher bus.Publisher, topic string) *Processor {
	return &Processor{artifacts: artifacts, extractor: extractor, failures: failures, publisher: publisher, topic: topic,
		now: func() time.Time { return time.Now().UTC() }}
}

// HandleMessage processes one DocumentJob. It returns an error only when the
// work should be retried by the bus (storage or event publishing failed);
// documents that cannot be read produce a failed event instead.
func (p *Processor) HandleMessage(ctx context.Context, msg bus.Message) error {
	job, err := models.DocumentJobFromJSON(msg.Value)
	if err != nil {
		// A malformed job will never succeed: dead-letter it
		return bus.Permanent(fmt.Errorf("decode document job: %w", err))
	}
	if job.TenantID == "" || job.PatientID == "" || job.SourceID == "" {
		return bus.Permanent(fmt.Errorf("document job %s: tenant, patient and source are required", job.SourceID))
	}
	start := time.Now()

	result, err := p.process(ctx, job)
	if errors.Is(err, ingest.ErrHeld) {
		logger.InfoCtx(ctx, "dropped a job for a held document", zap.String("tenant_id", job.TenantID), zap.String("source_id", job.SourceID))
		return nil
	}
	if errors.Is(err, errSourceDeleted) {
		logger.InfoCtx(ctx, "dropped a job for a deleted document", zap.String("tenant_id", job.TenantID), zap.String("source_id", job.SourceID))
		return nil
	}
	if err != nil {
		return err
	}
	event := &events.ExtractionCompleted{
		Envelope: events.Envelope{
			Type:       events.TypeExtractionCompleted,
			EventID:    uuid.NewString(),
			TenantID:   job.TenantID,
			OccurredAt: p.now(),
		},
		PatientID:      job.PatientID,
		SourceID:       job.SourceID,
		ClientRef:      job.ClientRef,
		DocumentType:   result.SourceType,
		Status:         result.Status,
		FactsExtracted: result.FactsExtracted,
		FactsStored:    result.FactsStored,
		FactIDs:        result.FactIDs,
		LinksStored:    result.LinksStored,
		NeedsReview:    result.NeedsReview,
		Replayed:       result.Replayed,
	}
	data, err := event.ToJSON()
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	if err := p.publisher.Publish(ctx, p.topic, event.Key(), data); err != nil {
		return fmt.Errorf("publish %s: %w", events.TypeExtractionCompleted, err)
	}
	logger.InfoCtx(ctx, "document processed",
		zap.String("tenant_id", job.TenantID),
		zap.String("source_id", job.SourceID),
		zap.String("status", result.Status),
		zap.Int("facts_stored", result.FactsStored),
		zap.Bool("replayed", result.Replayed),
		zap.Duration("duration", time.Since(start)),
	)
	return nil
}

func (p *Processor) process(ctx context.Context, job *models.DocumentJob) (*Result, error) {
	data, err := p.artifacts.Get(ctx, job.TenantID, job.SourceID)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			// The artifact is gone; retrying will not bring it back
			logger.WarnCtx(ctx, "source document bytes not found", zap.String("tenant_id", job.TenantID), zap.String("source_id", job.SourceID))
			now := p.now()
			if ferr := p.failures.RecordFailure(ctx, ingest.ExtractionLog{TenantID: job.TenantID, SourceID: job.SourceID,
				PatientID: job.PatientID, StartedAt: now, CompletedAt: now, SourceType: job.DocumentType,
				ErrorMessage: "artifact not found"}); errors.Is(ferr, ingest.ErrNotFound) {
				return nil, errSourceDeleted
			} else if ferr != nil {
				return nil, fmt.Errorf("record missing artifact: %w", ferr)
			}
			return failed(job.DocumentType), nil
		}
		return nil, fmt.Errorf("load source %s: %w", job.SourceID, err)
	}
	defer clear(data)
	return p.extractor.Process(ctx, job, data)
}
