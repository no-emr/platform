// Package erase deletes a personal record at its owner's request, and removes
// one document with what came from it (design.md §3.7). Document removal is
// the one exception to append-only history: it runs as the noemr_eraser
// database role, which only this package uses.
package erase

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/outbox"
	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/events"
	"github.com/no-emr/platform/pkg/logger"
)

// EraserRole is the database role that may delete facts and links
const EraserRole = "noemr_eraser"

// FreshSignIn is how recently the owner must have signed in to request deletion
const FreshSignIn = 10 * time.Minute

// Errors a caller maps to responses
var (
	ErrNotFound    = errors.New("not found")
	ErrNotPersonal = errors.New("only personal records are deleted by their owner; a provider's records are erased by its operator")
	ErrSignInAgain = errors.New("sign in again, then confirm within 10 minutes")
	ErrConfirm     = errors.New("confirm_patient_id must be the record's patient ID")
	ErrPending     = errors.New("deletion was already requested")
)

// Artifacts deletes stored files (implemented by vault.ArtifactStore)
type Artifacts interface {
	Delete(ctx context.Context, tenantID, objectID string) error
}

// Records erases a whole record: files, rows, keys (implemented by tenant.Service)
type Records interface {
	Delete(ctx context.Context, tenantID string) error
}

// Service deletes records and removes documents
type Service struct {
	db        db.DB
	artifacts Artifacts
	records   Records
	window    time.Duration
	publisher bus.Publisher
	now       func() time.Time
}

// New creates the service; window is how long a deletion can be cancelled
func New(database db.DB, artifacts Artifacts, records Records, window time.Duration) *Service {
	if window <= 0 {
		window = 72 * time.Hour
	}
	return &Service{db: database, artifacts: artifacts, records: records, window: window, now: time.Now}
}

// WithPublisher publishes record.erased on the events topic after each
// erasure. The record's outbox and webhooks are gone by then, so the event
// goes straight to the bus, once: a failed publish is logged, not retried.
func (s *Service) WithPublisher(p bus.Publisher) *Service {
	s.publisher = p
	return s
}

// Deletion is a requested deletion
type Deletion struct {
	PatientID   string    `json:"patient_id"`
	RequestedAt time.Time `json:"requested_at"`
	EraseAfter  time.Time `json:"erase_after"`
}

// Request locks the record at once and schedules it for erasure after the
// window. The caller must be its owner or custodian (checked by access), have
// signed in within FreshSignIn, and name the record again to confirm.
func (s *Service) Request(ctx context.Context, d *access.Decision, confirm string) (*Deletion, error) {
	if confirm != d.PatientID {
		return nil, ErrConfirm
	}
	if d.Caller.SignedInAt.IsZero() || s.now().Sub(d.Caller.SignedInAt) > FreshSignIn {
		return nil, ErrSignInAgain
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	out := &Deletion{PatientID: d.PatientID, RequestedAt: now, EraseAfter: now.Add(s.window)}
	err := s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		var kind string
		if err := tx.QueryRow(ctx, `SELECT org_type FROM tenants WHERE id = $1`, d.TenantID).Scan(&kind); err != nil {
			return err
		}
		if kind != "individual" {
			return ErrNotPersonal
		}
		res, err := tx.Exec(ctx, `INSERT INTO record_deletion (tenant_id, patient_id, requested_by, requested_at, erase_after)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT (tenant_id) DO NOTHING`,
			d.TenantID, d.PatientID, d.Caller.ActorID, out.RequestedAt, out.EraseAfter)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil // requested before
		}
		return outbox.Emit(ctx, tx, d.TenantID, &events.DeletionChanged{
			Envelope:   events.NewEnvelope(events.TypeDeletionRequested, d.TenantID, now),
			Action:     events.Action{PatientID: d.PatientID, By: d.Caller.ActorID},
			EraseAfter: &out.EraseAfter,
		})
	})
	if err != nil {
		return nil, err
	}
	// The lock: tenants is not writable by the application role. Until the
	// status changes the request is inert, because the sweep erases only
	// records whose status is 'deleting'.
	res, err := s.db.Exec(ctx, `UPDATE tenants SET status = 'deleting' WHERE id::text = $1 AND status = 'active'`, d.TenantID)
	if err != nil {
		return nil, fmt.Errorf("lock record: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, ErrPending
	}
	logger.InfoCtx(ctx, "record deletion requested", zap.String("tenant_id", d.TenantID), zap.Time("erase_after", out.EraseAfter))
	return out, nil
}

// Cancel unlocks a record whose deletion window has not ended
func (s *Service) Cancel(ctx context.Context, d *access.Decision) error {
	var found bool
	err := s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		res, err := tx.Exec(ctx, `DELETE FROM record_deletion WHERE tenant_id = $1 AND erase_after > $2`, d.TenantID, s.now())
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if found = n == 1; !found {
			return nil
		}
		return outbox.Emit(ctx, tx, d.TenantID, &events.DeletionChanged{
			Envelope: events.NewEnvelope(events.TypeDeletionCancelled, d.TenantID, s.now()),
			Action:   events.Action{PatientID: d.PatientID, By: d.Caller.ActorID},
		})
	})
	if err != nil {
		return fmt.Errorf("cancel deletion: %w", err)
	}
	if !found {
		return ErrNotFound
	}
	if _, err := s.db.Exec(ctx, `UPDATE tenants SET status = 'active' WHERE id::text = $1 AND status = 'deleting'`, d.TenantID); err != nil {
		return fmt.Errorf("unlock record: %w", err)
	}
	logger.InfoCtx(ctx, "record deletion cancelled", zap.String("tenant_id", d.TenantID))
	return nil
}

// Sweep erases records whose window has ended and removes expired exports.
// Each step can run again after a failure. It runs as the schema owner,
// across records, from the dispatcher.
func (s *Service) Sweep(ctx context.Context) (erased int, err error) {
	due, err := s.ids(ctx, `SELECT d.tenant_id::text, '' FROM record_deletion d JOIN tenants t ON t.id = d.tenant_id
		WHERE t.status = 'deleting' AND d.erase_after <= $1 ORDER BY d.erase_after LIMIT 100`)
	if err != nil {
		return 0, fmt.Errorf("find due deletions: %w", err)
	}
	for _, x := range due {
		// tenant.Service.Delete: grants and shares end with the lock; then
		// stored files, then rows (keys with them), then cached keys
		if err := s.records.Delete(ctx, x[0]); err != nil {
			return erased, fmt.Errorf("erase record %s: %w", x[0], err)
		}
		erased++
		logger.InfoCtx(ctx, "record erased", zap.String("tenant_id", x[0]))
		s.announceErased(ctx, x[0])
	}
	expired, err := s.ids(ctx, `SELECT tenant_id::text, id::text FROM record_export WHERE expires_at <= $1 LIMIT 1000`)
	if err != nil {
		return erased, fmt.Errorf("find expired exports: %w", err)
	}
	for _, x := range expired {
		if err := s.artifacts.Delete(ctx, x[0], "exports/"+x[1]); err != nil {
			return erased, fmt.Errorf("delete expired export: %w", err)
		}
		if _, err := s.db.Exec(ctx, `DELETE FROM record_export WHERE id::text = $1`, x[1]); err != nil {
			return erased, fmt.Errorf("delete expired export: %w", err)
		}
	}
	return erased, nil
}

func (s *Service) announceErased(ctx context.Context, tenantID string) {
	if s.publisher == nil {
		return
	}
	e := &events.RecordErased{Envelope: events.NewEnvelope(events.TypeRecordErased, tenantID, s.now())}
	payload, err := json.Marshal(e)
	if err == nil {
		err = s.publisher.Publish(ctx, bus.TopicEvents, e.Key(), payload)
	}
	if err != nil {
		logger.WarnCtx(ctx, "record.erased not published", zap.String("tenant_id", tenantID), zap.Error(err))
	}
}

// Run sweeps every interval until ctx ends
func (s *Service) Run(ctx context.Context, interval time.Duration) error {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if _, err := s.Sweep(ctx); err != nil && ctx.Err() == nil {
			logger.ErrorCtx(ctx, "erase sweep failed", zap.Error(err))
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

func (s *Service) ids(ctx context.Context, query string) ([][2]string, error) {
	rows, err := s.db.Query(ctx, query, s.now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			return nil, err
		}
		out = append(out, [2]string{a, b})
	}
	return out, rows.Err()
}

// Removal is what removing a document left behind
type Removal struct {
	SourceID     string    `json:"source_id"`
	FactsRemoved int       `json:"facts_removed"`
	RemovedAt    time.Time `json:"removed_at"`
}

// RemoveDocument erases one document: its stored file, the facts that came
// from it and every later version of them, their links, and its extraction
// runs. A tombstone keeps the ID and times. Repeating it returns the tombstone.
func (s *Service) RemoveDocument(ctx context.Context, d *access.Decision, sourceID string) (*Removal, error) {
	if prior, err := s.tombstone(ctx, d, sourceID); err != nil || prior != nil {
		return prior, err
	}
	var received time.Time
	err := s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT received_at FROM source_document WHERE tenant_id = $1 AND patient_id = $2 AND id::text = $3`,
			d.TenantID, d.PatientID, sourceID).Scan(&received)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find document: %w", err)
	}
	// Shares that include it end first, then files go, then rows. If a later
	// step fails, running again finishes the job.
	var shares, endedNow []string
	err = db.WithTenant(ctx, s.db, EraserRole, d.TenantID, func(tx db.Tx) error {
		ended, err := tx.Query(ctx, `
			WITH ended AS (
				INSERT INTO grant_revocation (grant_id, tenant_id, revoked_by)
				SELECT sh.grant_id, sh.tenant_id, $3 FROM share sh JOIN share_source x ON x.share_id = sh.id
				WHERE x.tenant_id = $1 AND x.source_id::text = $2
				ON CONFLICT (grant_id) DO NOTHING RETURNING grant_id)
			SELECT sh.id::text FROM share sh JOIN ended e ON e.grant_id = sh.grant_id`, d.TenantID, sourceID, d.Caller.ActorID)
		if err != nil {
			return err
		}
		for ended.Next() {
			var id string
			if err := ended.Scan(&id); err != nil {
				ended.Close()
				return err
			}
			endedNow = append(endedNow, id)
		}
		ended.Close()
		if err := ended.Err(); err != nil {
			return err
		}
		// Every share that included it, ended now or on an interrupted earlier run
		more, err := tx.Query(ctx, `SELECT share_id::text FROM share_source WHERE tenant_id = $1 AND source_id::text = $2`, d.TenantID, sourceID)
		if err != nil {
			return err
		}
		defer more.Close()
		for more.Next() {
			var id string
			if err := more.Scan(&id); err != nil {
				return err
			}
			shares = append(shares, id)
		}
		return more.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("end shares: %w", err)
	}
	for _, id := range shares {
		if err := s.artifacts.Delete(ctx, d.TenantID, "shares/"+id); err != nil {
			return nil, fmt.Errorf("delete share copy: %w", err)
		}
	}
	if err := s.artifacts.Delete(ctx, d.TenantID, sourceID); err != nil {
		return nil, fmt.Errorf("delete document file: %w", err)
	}
	out := &Removal{SourceID: sourceID, RemovedAt: s.now().UTC().Truncate(time.Microsecond)}
	err = db.WithTenant(ctx, s.db, EraserRole, d.TenantID, func(tx db.Tx) error {
		// Facts from the document, and corrections of them (which carry its content)
		res, err := tx.Exec(ctx, `
			WITH RECURSIVE removed(fact_id) AS (
				SELECT fact_id FROM patient_fact WHERE tenant_id = $1 AND source_id::text = $2
				UNION
				SELECT f.fact_id FROM patient_fact f JOIN removed r ON f.supersedes_fact_id = r.fact_id WHERE f.tenant_id = $1
			)
			DELETE FROM patient_fact WHERE tenant_id = $1 AND fact_id IN (SELECT fact_id FROM removed)`, d.TenantID, sourceID)
		if err != nil {
			return fmt.Errorf("remove facts: %w", err)
		}
		n, _ := res.RowsAffected()
		out.FactsRemoved = int(n)
		// Links go with their facts; the source's own extraction runs and links with it
		if _, err := tx.Exec(ctx, `DELETE FROM source_document WHERE tenant_id = $1 AND id::text = $2`, d.TenantID, sourceID); err != nil {
			return fmt.Errorf("remove document: %w", err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO document_tombstone (source_id, tenant_id, patient_id, received_at, removed_at, removed_by, facts_removed)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, sourceID, d.TenantID, d.PatientID, received, out.RemovedAt, d.Caller.ActorID, out.FactsRemoved); err != nil {
			return err
		}
		action := events.Action{PatientID: d.PatientID, By: d.Caller.ActorID}
		for _, id := range endedNow {
			if err := outbox.Emit(ctx, tx, d.TenantID, &events.ShareChanged{
				Envelope: events.NewEnvelope(events.TypeShareRevoked, d.TenantID, out.RemovedAt), Action: action,
				ShareID: id, Reason: events.ShareEndedByRemoval,
			}); err != nil {
				return err
			}
		}
		return outbox.Emit(ctx, tx, d.TenantID, &events.DocumentRemoved{
			Envelope: events.NewEnvelope(events.TypeDocumentRemoved, d.TenantID, out.RemovedAt), Action: action,
			SourceID: sourceID, FactsRemoved: out.FactsRemoved,
		})
	})
	if err != nil {
		return nil, err
	}
	logger.InfoCtx(ctx, "document removed", zap.String("tenant_id", d.TenantID), zap.String("source_id", sourceID),
		zap.Int("facts_removed", out.FactsRemoved))
	return out, nil
}

func (s *Service) tombstone(ctx context.Context, d *access.Decision, sourceID string) (*Removal, error) {
	out := &Removal{SourceID: sourceID}
	err := s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT facts_removed, removed_at FROM document_tombstone
			WHERE tenant_id = $1 AND patient_id = $2 AND source_id::text = $3`, d.TenantID, d.PatientID, sourceID).
			Scan(&out.FactsRemoved, &out.RemovedAt)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find tombstone: %w", err)
	}
	return out, nil
}
