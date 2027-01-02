// Package inbox holds documents the owner has not accepted yet: files from
// unknown senders, and documents whose name does not match the record
// (design.md §4.1). A held document is stored encrypted and is not read by a
// model until the owner accepts it.
package inbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/outbox"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/events"
)

// Sender labels on every document
const (
	// SenderOwner is the owner or anyone they allow to add (a grant)
	SenderOwner = "owner"
	// SenderVerified is a sender the host checked: a system key it issued
	SenderVerified = "verified"
	// SenderUnknown is anyone else; their documents are held
	SenderUnknown = "unknown"
)

// Reasons a document is held
const (
	ReasonUnknownSender = "unknown_sender"
	ReasonWrongPerson   = "wrong_person"
)

// Errors a caller maps to responses
var (
	ErrNotFound = errors.New("held document not found")
	ErrNotHeld  = errors.New("document is not held")
)

// Keys seal and open the record's name (implemented by vault.Vault)
type Keys interface {
	Seal(ctx context.Context, tenantID, purpose, recordID string, plaintext []byte) ([]byte, error)
	Open(ctx context.Context, tenantID, purpose, recordID string, ciphertext []byte) ([]byte, error)
}

// purposeIdentifier matches vault.PurposeIdentifier: the name is identity data
const purposeIdentifier = "patient_identifier"

// NameRecord is the record ID the sealed name is bound to
func NameRecord(patientID string) string { return "name:" + patientID }

// Service keeps the record's name and the inbox
type Service struct {
	db   db.DB
	keys Keys
	now  func() time.Time
}

// New creates the inbox service
func New(database db.DB, keys Keys) *Service {
	return &Service{db: database, keys: keys, now: time.Now}
}

// MaxName bounds the record's name
const MaxName = 200

// SetName stores the record's name, sealed. d must come from an ActionManage decision.
func (s *Service) SetName(ctx context.Context, d *access.Decision, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > MaxName {
		return &ValidationError{fmt.Sprintf("name must be 1 to %d characters", MaxName)}
	}
	if len(tokens(name)) == 0 {
		return &ValidationError{"name must contain letters"}
	}
	enc, err := s.keys.Seal(ctx, d.TenantID, purposeIdentifier, NameRecord(d.PatientID), []byte(name))
	if err != nil {
		return fmt.Errorf("seal name: %w", err)
	}
	return s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE patient SET name_enc = $3 WHERE tenant_id = $1 AND id::text = $2`, d.TenantID, d.PatientID, enc)
		return err
	})
}

// RecordName returns the record's name, or "" when none is set
func (s *Service) RecordName(ctx context.Context, tenantID, patientID string) (string, error) {
	var enc []byte
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT name_enc FROM patient WHERE tenant_id = $1 AND id::text = $2`, tenantID, patientID).Scan(&enc)
	})
	if errors.Is(err, sql.ErrNoRows) || (err == nil && len(enc) == 0) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read name: %w", err)
	}
	plain, err := s.keys.Open(ctx, tenantID, purposeIdentifier, NameRecord(patientID), enc)
	if err != nil {
		return "", fmt.Errorf("open name: %w", err)
	}
	return string(plain), nil
}

// NamesMatch reports whether the name on a document could be the record's.
// It answers false only when both names have words and share none, ignoring
// case, accents, punctuation, word order and titles. Missing names match:
// nothing can be told from them.
func NamesMatch(onDocument, ofRecord string) bool {
	a, b := tokens(onDocument), tokens(ofRecord)
	if len(a) == 0 || len(b) == 0 {
		return true
	}
	for t := range a {
		if b[t] {
			return true
		}
	}
	return false
}

// titles are not names
var titles = map[string]bool{"mr": true, "mrs": true, "ms": true, "miss": true, "mx": true, "dr": true,
	"prof": true, "sri": true, "shri": true, "smt": true, "sr": true, "jr": true}

func tokens(name string) map[string]bool {
	var b strings.Builder
	for _, r := range norm.NFKD.String(strings.ToLower(name)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	out := map[string]bool{}
	for _, t := range strings.Fields(b.String()) {
		if len([]rune(t)) >= 2 && !titles[t] {
			out[t] = true
		}
	}
	return out
}

// Hold moves a document being processed to the inbox. Nothing extracted from
// it is stored. Holding twice adds nothing.
func (s *Service) Hold(ctx context.Context, tenantID, sourceID, reason string) error {
	return s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE source_document SET processing_status = 'held', processing_started_at = NULL
			WHERE tenant_id = $1 AND id::text = $2 AND processing_status = 'processing'`, tenantID, sourceID)
		if err != nil {
			return err
		}
		if n, err := tag.RowsAffected(); err != nil || n == 0 {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO document_hold (tenant_id, source_id, reason) VALUES ($1, $2, $3)`, tenantID, sourceID, reason)
		return err
	})
}

// Item is one held document. It carries no content: the owner opens the
// original to decide.
type Item struct {
	SourceID   string    `json:"source_id"`
	Reason     string    `json:"reason"`
	Sender     string    `json:"sender,omitempty"`
	MimeType   string    `json:"mime_type"`
	SizeBytes  int64     `json:"size_bytes"`
	ReceivedAt time.Time `json:"received_at"`
	HeldAt     time.Time `json:"held_at"`
}

// List returns the record's held documents, oldest first. d must come from
// an ActionManage decision.
func (s *Service) List(ctx context.Context, d *access.Decision) ([]Item, error) {
	out := []Item{}
	err := s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT sd.id::text, h.reason, COALESCE(sd.sender, ''), sd.mime_type, sd.size_bytes, sd.received_at, h.held_at
			FROM source_document sd
			JOIN LATERAL (SELECT reason, held_at FROM document_hold h WHERE h.tenant_id = sd.tenant_id AND h.source_id = sd.id
				ORDER BY held_at DESC LIMIT 1) h ON true
			WHERE sd.tenant_id = $1 AND sd.patient_id::text = $2 AND sd.processing_status = 'held'
			ORDER BY h.held_at`, d.TenantID, d.PatientID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var it Item
			if err := rows.Scan(&it.SourceID, &it.Reason, &it.Sender, &it.MimeType, &it.SizeBytes, &it.ReceivedAt, &it.HeldAt); err != nil {
				return err
			}
			out = append(out, it)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("list inbox: %w", err)
	}
	return out, nil
}

// Accepted is a released document, ready to be queued
type Accepted struct {
	SourceID   string
	MimeType   string
	SizeBytes  int64
	ReceivedAt time.Time
	ClientRef  string
	TypeHint   string
	// Reason it was held; after wrong_person the owner has confirmed the name
	Reason string
}

// Accept releases a held document so it can be queued for extraction. d
// must come from an ActionManage decision by a signed-in person. Accepting a
// document already released and still waiting returns it again, so a failed
// queue can be retried.
func (s *Service) Accept(ctx context.Context, d *access.Decision, sourceID string) (*Accepted, error) {
	a := &Accepted{SourceID: sourceID}
	err := s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		var status string
		var holdID sql.NullString
		var released bool
		err := tx.QueryRow(ctx, `
			SELECT sd.processing_status, sd.mime_type, sd.size_bytes, sd.received_at,
				COALESCE(sd.metadata->>'client_ref', ''), COALESCE(sd.metadata->>'document_type_hint', ''),
				h.id::text, COALESCE(h.reason, ''), r.hold_id IS NOT NULL
			FROM source_document sd
			LEFT JOIN LATERAL (SELECT id, reason FROM document_hold h WHERE h.tenant_id = sd.tenant_id AND h.source_id = sd.id
				ORDER BY held_at DESC LIMIT 1) h ON true
			LEFT JOIN hold_release r ON r.hold_id = h.id
			WHERE sd.tenant_id = $1 AND sd.patient_id::text = $2 AND sd.id::text = $3`,
			d.TenantID, d.PatientID, sourceID).Scan(&status, &a.MimeType, &a.SizeBytes, &a.ReceivedAt, &a.ClientRef, &a.TypeHint,
			&holdID, &a.Reason, &released)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		switch {
		case status == "pending" && released:
			return nil // released before; queue again
		case status != "held" || !holdID.Valid:
			return ErrNotHeld
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hold_release (hold_id, tenant_id, released_by) VALUES ($1, $2, $3)`,
			holdID.String, d.TenantID, d.Caller.ActorID); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE source_document SET processing_status = 'pending' WHERE tenant_id = $1 AND id::text = $2`,
			d.TenantID, sourceID); err != nil {
			return err
		}
		return outbox.Emit(ctx, tx, d.TenantID, &events.InboxAccepted{
			Envelope: events.NewEnvelope(events.TypeInboxAccepted, d.TenantID, s.now()),
			Action:   events.Action{PatientID: d.PatientID, By: d.Caller.ActorID},
			SourceID: sourceID,
		})
	})
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNotHeld) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("accept held document: %w", err)
	}
	return a, nil
}

// ValidationError is a request that can never succeed as written
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }
