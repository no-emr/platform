//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/pkg/db"
)

// TestDocumentProcessingClaim checks the claim that makes at-least-once
// delivery safe: a document is processed by one worker at a time, taken over
// when a worker's claim is stale, and never twice once completed.
func TestDocumentProcessingClaim(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tenantID := createTenant(t, e)

	// Documents
	sourceID := uuid.New().String()
	if _, err := e.sources.CreateSource(ctx, ingest.NewSource(sourceID, tenantID, "chat", "msg-"+sourceID, "image/jpeg", "file:///x", []byte("x"))); err != nil {
		t.Fatal(err)
	}
	if err := e.sources.StartProcessing(ctx, tenantID, sourceID, "", ingest.DocUnknown); err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if err := e.sources.StartProcessing(ctx, tenantID, sourceID, "", ingest.DocUnknown); !errors.Is(err, ingest.ErrProcessingInProgress) {
		t.Fatalf("second claim = %v, want ErrProcessingInProgress", err)
	}
	// A crashed worker's claim expires after the lease
	setStarted := func(age time.Duration) {
		t.Helper()
		if err := e.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE source_document SET processing_started_at = NOW() - make_interval(secs => $2) WHERE id = $1`,
				sourceID, age.Seconds())
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	setStarted(ingest.ProcessingLease + time.Minute)
	if err := e.sources.StartProcessing(ctx, tenantID, sourceID, "", ingest.DocUnknown); err != nil {
		t.Fatalf("takeover of stale claim: %v", err)
	}
	if err := e.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		return ingest.SetStatus(ctx, tx, tenantID, sourceID, ingest.StatusCompleted)
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.sources.StartProcessing(ctx, tenantID, sourceID, "", ingest.DocUnknown); !errors.Is(err, ingest.ErrAlreadyProcessed) {
		t.Fatalf("claim after completion = %v, want ErrAlreadyProcessed", err)
	}
	if err := e.sources.StartProcessing(ctx, tenantID, uuid.New().String(), "", ingest.DocUnknown); !errors.Is(err, ingest.ErrNotFound) {
		t.Fatalf("claim of unknown source = %v, want ErrNotFound", err)
	}
	// RLS: another tenant cannot claim it
	if err := e.sources.StartProcessing(ctx, createTenant(t, e), sourceID, "", ingest.DocUnknown); !errors.Is(err, ingest.ErrNotFound) {
		t.Fatalf("claim from another tenant = %v, want ErrNotFound", err)
	}
}
