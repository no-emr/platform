package ingest

import (
	"context"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/pkg/db"
)

// Writer commits an extraction (log, facts, links, source status) in one transaction
type Writer struct {
	db     db.DB
	facts  clinical.FactStore
	sealer Sealer
}

// WithSealer encrypts extraction payloads before they are written
func (w *Writer) WithSealer(sealer Sealer) *Writer {
	w.sealer = sealer
	return w
}

// NewWriter creates a writer
func NewWriter(database db.DB, facts clinical.FactStore) *Writer {
	return &Writer{db: database, facts: facts}
}

// Commit writes the extraction log, facts and links and marks the source
// completed. It returns the stored fact IDs in outcome.Facts order.
func (w *Writer) Commit(ctx context.Context, log ExtractionLog, outcome clinical.Outcome) ([]string, error) {
	return w.commit(ctx, log, outcome, "", "extraction", nil)
}

// commit returns the stored fact IDs in outcome.Facts order. emit (may be nil)
// runs last in the transaction, to record the event of the write.
func (w *Writer) commit(ctx context.Context, log ExtractionLog, outcome clinical.Outcome, recordedBy, origin string, emit func(tx db.Tx, factIDs []string) error) ([]string, error) {
	log, err := SealPayload(ctx, w.sealer, log)
	if err != nil {
		return nil, err
	}
	var ids []string
	err = w.db.WithTenant(ctx, log.TenantID, func(tx db.Tx) error {
		if err := InsertExtractionLog(ctx, tx, log); err != nil {
			return err
		}
		var err error
		ids, err = w.facts.InsertFacts(ctx, tx, log.TenantID, log.PatientID, log.SourceID, outcome.Facts)
		if err != nil {
			return err
		}
		links := ResolveLinks(outcome.Links, ids, log.SourceID, log.OntologyVersion)
		for i := range links {
			links[i].RecordedBy = recordedBy
			links[i].Origin = origin
		}
		if err := w.facts.InsertLinks(ctx, tx, log.TenantID, log.PatientID, links); err != nil {
			return err
		}
		if err := SetStatus(ctx, tx, log.TenantID, log.SourceID, StatusCompleted); err != nil {
			return err
		}
		if emit != nil {
			return emit(tx, ids)
		}
		return nil
	})
	return ids, err
}

// ResolveLinks maps prepared links (fact indices) to stored fact IDs
func ResolveLinks(prepared []clinical.PreparedLink, factIDs []string, sourceID, ontologyVersion string) []clinical.NewLink {
	endpoint := func(index int, factID string) string {
		if index >= 0 && index < len(factIDs) {
			return factIDs[index]
		}
		return factID
	}
	links := make([]clinical.NewLink, 0, len(prepared))
	for _, l := range prepared {
		links = append(links, clinical.NewLink{
			SourceFactID:    endpoint(l.SourceIndex, l.SourceFactID),
			TargetFactID:    endpoint(l.TargetIndex, l.TargetFactID),
			Type:            l.Type,
			Rationale:       l.Rationale,
			Confidence:      l.Confidence,
			Origin:          "extraction",
			SourceID:        sourceID,
			OntologyVersion: ontologyVersion,
		})
	}
	return links
}
