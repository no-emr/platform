package ingest

import (
	"context"
	"fmt"
	"time"

	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/events"
)

// Review decisions (design.md §4.4). The latest decision about a fact counts.
const (
	ReviewConfirmed = "confirmed"
	ReviewCorrected = "corrected"
	ReviewRejected  = "rejected"
)

// Review is one decision about a fact
type Review struct {
	ReviewID        string    `json:"review_id"`
	FactID          string    `json:"fact_id"`
	Decision        string    `json:"decision"`
	CorrectedFactID string    `json:"corrected_fact_id,omitempty"`
	ReviewedBy      string    `json:"reviewed_by"`
	ReviewedAt      time.Time `json:"reviewed_at"`
}

// ReviewFact appends a person's decision: confirmed or rejected. A
// correction is made with CorrectFact, which records its own review. A
// rejected fact leaves the current views and stays in the history.
func (s *WriteService) ReviewFact(ctx context.Context, tenantID, patientID string, actor Actor, factID, decision string) (*Review, error) {
	if decision != ReviewConfirmed && decision != ReviewRejected {
		return nil, &ValidationError{Problems: []string{"decision must be confirmed or rejected; to correct a fact, use corrections"}}
	}
	facts, err := s.facts.FactsByID(ctx, tenantID, patientID, []string{factID})
	if err != nil {
		return nil, err
	}
	if len(facts) == 0 {
		return nil, ErrNotFound
	}
	superseded, err := s.facts.IsSuperseded(ctx, tenantID, factID)
	if err != nil {
		return nil, err
	}
	if superseded {
		return nil, fmt.Errorf("%w: fact was corrected; review its latest version", ErrConflict)
	}
	var out *Review
	err = s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		id, err := insertReview(ctx, tx, tenantID, patientID, factID, decision, "", actor.ID)
		if err != nil {
			return err
		}
		out = &Review{ReviewID: id, FactID: factID, Decision: decision, ReviewedBy: actor.ID}
		if err := tx.QueryRow(ctx, `SELECT reviewed_at FROM fact_review WHERE id = $1`, id).Scan(&out.ReviewedAt); err != nil {
			return err
		}
		return emit(ctx, tx, tenantID, &events.FactReviewed{
			Envelope: s.envelope(events.TypeFactReviewed, tenantID), Change: change(patientID, actor),
			FactID: factID, ReviewID: id, Decision: decision,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("review fact: %w", err)
	}
	return out, nil
}

// Reviews lists the decisions about a fact, oldest first
func (s *WriteService) Reviews(ctx context.Context, tenantID, patientID, factID string) ([]Review, error) {
	out := []Review{}
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id::text, fact_id::text, decision, COALESCE(corrected_fact_id::text, ''), reviewed_by, reviewed_at
			FROM fact_review WHERE tenant_id = $1 AND patient_id::text = $2 AND fact_id::text = $3 ORDER BY reviewed_at, id`,
			tenantID, patientID, factID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r Review
			if err := rows.Scan(&r.ReviewID, &r.FactID, &r.Decision, &r.CorrectedFactID, &r.ReviewedBy, &r.ReviewedAt); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("list reviews: %w", err)
	}
	return out, nil
}

func insertReview(ctx context.Context, tx db.Tx, tenantID, patientID, factID, decision, correctedFactID, actorID string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `INSERT INTO fact_review (tenant_id, patient_id, fact_id, decision, corrected_fact_id, reviewed_by)
		VALUES ($1, $2, $3, $4, NULLIF($5, '')::uuid, $6) RETURNING id::text`,
		tenantID, patientID, factID, decision, correctedFactID, actorID).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("record review: %w", err)
	}
	return id, nil
}
