package share

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/outbox"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/events"
)

// Errors a caller maps to responses
var (
	ErrNotFound      = errors.New("share not found")
	ErrWrongPasscode = errors.New("wrong passcode")
	// ErrPasscodeRequired: no passcode was given for a link that has one. It
	// is not counted as a wrong passcode, so a viewer page can ask for it.
	ErrPasscodeRequired = errors.New("this link needs a passcode")
	ErrDisabled         = errors.New("this link was disabled after too many wrong passcodes")
)

// MinPasscode is the shortest passcode accepted
const MinPasscode = 6

// Artifacts stores files encrypted under the record's keys (implemented by vault.ArtifactStore)
type Artifacts interface {
	Put(ctx context.Context, tenantID, objectID string, data []byte, contentType string) (string, error)
	Get(ctx context.Context, tenantID, objectID string) ([]byte, error)
	Delete(ctx context.Context, tenantID, objectID string) error
}

// Access holds the grant rules a share relies on (implemented by access.Service)
type Access interface {
	GrantShare(ctx context.Context, d *access.Decision, expiresAt time.Time) (principalID, grantID string, err error)
	Revoke(ctx context.Context, caller access.Caller, patientID, grantID string) (*access.Grant, error)
	Authorize(ctx context.Context, caller access.Caller, action access.Action, req access.Request) (*access.Decision, error)
}

// Service builds visit summaries and the share links that carry them
type Service struct {
	facts     FactReader
	db        db.DB
	artifacts Artifacts
	access    Access
	template  Template
	now       func() time.Time
}

// New creates the share service. Without db, artifacts and access it builds
// visit summaries only.
func New(facts FactReader) *Service {
	return &Service{facts: facts, template: DefaultTemplate, now: time.Now}
}

// WithLinks enables share links
func (s *Service) WithLinks(database db.DB, artifacts Artifacts, a Access) *Service {
	s.db, s.artifacts, s.access = database, artifacts, a
	return s
}

// VisitSummary builds the record's current visit summary
func (s *Service) VisitSummary(ctx context.Context, tenantID, patientID string) (*Summary, error) {
	return Build(ctx, s.facts, tenantID, patientID, s.template, s.now(), nil)
}

// ValidationError is a request that can never succeed as written
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

// NewShare is what the owner chose to share
type NewShare struct {
	ExpiresAt time.Time `json:"expires_at"`
	// Passcode, when set, must be given to open the link
	Passcode string `json:"passcode"`
	// LeaveOut are facts the owner took out after previewing the summary
	LeaveOut []string `json:"leave_out"`
}

// Created is a new share. Key is shown once: the server keeps neither it nor
// anything it could be recovered from.
type Created struct {
	Share
	// Key decrypts the copy; put it in the link's fragment (#...), which
	// browsers do not send to servers
	Key string `json:"key"`
	// OpenPath is where the viewer's browser posts to get the encrypted copy
	OpenPath string `json:"open_path"`
	// ViewPath is the viewer page on the API host; the link is
	// <API base URL><ViewPath>#<Key>
	ViewPath string `json:"view_path"`
}

// Share is a share as its owner sees it
type Share struct {
	ShareID     string     `json:"share_id"`
	GrantID     string     `json:"grant_id"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	Passcode    bool       `json:"passcode"`
	LeftOut     int        `json:"left_out"`
	Documents   int        `json:"documents"`
	Failures    int        `json:"failed_passcodes"`
	EndedAt     *time.Time `json:"ended_at,omitempty"`
	State       string     `json:"state"` // active, expired, ended, disabled
	maxFailures int
}

// Copy is the plaintext of a share: the summary and the originals it cites
type Copy struct {
	Format    string     `json:"format"`
	Version   int        `json:"version"`
	Summary   *Summary   `json:"summary"`
	Documents []Document `json:"documents"`
}

// Document is one cited original, unchanged
type Document struct {
	SourceID string `json:"source_id"`
	MimeType string `json:"mime_type"`
	Content  []byte `json:"content"` // base64 in JSON
}

// Create freezes the visit summary, minus what the owner left out, with the
// originals it cites, and encrypts it under a fresh key for one link. d must
// come from an ActionShare decision.
func (s *Service) Create(ctx context.Context, d *access.Decision, req NewShare) (*Created, error) {
	if s.db == nil {
		return nil, errors.New("share links are not configured")
	}
	if req.Passcode != "" && len([]rune(req.Passcode)) < MinPasscode {
		return nil, &ValidationError{fmt.Sprintf("passcode must be at least %d characters", MinPasscode)}
	}
	leaveOut := map[string]bool{}
	for _, id := range req.LeaveOut {
		leaveOut[id] = true
	}
	summary, err := Build(ctx, s.facts, d.TenantID, d.PatientID, s.template, s.now(), leaveOut)
	if err != nil {
		return nil, err
	}
	docs, err := s.originals(ctx, d, summary.Sources())
	if err != nil {
		return nil, err
	}
	plain, err := json.Marshal(Copy{Format: "noemr-share", Version: 1, Summary: summary, Documents: docs})
	if err != nil {
		return nil, err
	}
	shareID := uuid.NewString()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	sealed, err := sealCopy(key, shareID, plain)
	if err != nil {
		return nil, err
	}
	var hash string
	if req.Passcode != "" {
		if hash, err = hashPasscode(req.Passcode); err != nil {
			return nil, err
		}
	}

	principalID, grantID, err := s.access.GrantShare(ctx, d, req.ExpiresAt)
	if err != nil {
		return nil, err
	}
	if _, err := s.artifacts.Put(ctx, d.TenantID, objectID(shareID), sealed, "application/octet-stream"); err != nil {
		return nil, fmt.Errorf("store share copy: %w", err)
	}
	out := &Created{Share: Share{ShareID: shareID, GrantID: grantID, CreatedAt: s.now().UTC().Truncate(time.Microsecond),
		ExpiresAt: req.ExpiresAt.UTC(), Passcode: hash != "", LeftOut: summary.LeftOut, Documents: len(docs), State: "active"},
		Key: base64.RawURLEncoding.EncodeToString(key), OpenPath: "/v1/shares/" + shareID + "/open", ViewPath: "/s/" + shareID}
	err = s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO share (id, tenant_id, patient_id, grant_id, principal_id, created_by, created_at, expires_at,
			passcode_hash, size_bytes, left_out) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, ''), $10, $11)`,
			shareID, d.TenantID, d.PatientID, grantID, principalID, d.Caller.ActorID, out.CreatedAt, out.ExpiresAt,
			hash, len(sealed), summary.LeftOut); err != nil {
			return err
		}
		for _, doc := range summary.Sources() {
			if _, err := tx.Exec(ctx, `INSERT INTO share_source (share_id, tenant_id, source_id) VALUES ($1, $2, $3)`, shareID, d.TenantID, doc); err != nil {
				return err
			}
		}
		return outbox.Emit(ctx, tx, d.TenantID, &events.ShareChanged{
			Envelope: events.NewEnvelope(events.TypeShareCreated, d.TenantID, out.CreatedAt),
			Action:   events.Action{PatientID: d.PatientID, By: d.Caller.ActorID},
			ShareID:  shareID, GrantID: grantID, ExpiresAt: &out.ExpiresAt,
		})
	})
	if err != nil {
		_ = s.artifacts.Delete(ctx, d.TenantID, objectID(shareID))
		_, _ = s.access.Revoke(ctx, d.Caller, d.PatientID, grantID)
		return nil, fmt.Errorf("record share: %w", err)
	}
	return out, nil
}

// originals loads the cited documents that have a stored file
func (s *Service) originals(ctx context.Context, d *access.Decision, sources []string) ([]Document, error) {
	if len(sources) == 0 {
		return []Document{}, nil
	}
	var docs []Document
	err := s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id::text, mime_type FROM source_document
			WHERE tenant_id = $1 AND patient_id = $2 AND id::text = ANY($3) AND storage_uri NOT LIKE 'inline:%'`, d.TenantID, d.PatientID, sources)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var doc Document
			if err := rows.Scan(&doc.SourceID, &doc.MimeType); err != nil {
				return err
			}
			docs = append(docs, doc)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("find cited documents: %w", err)
	}
	for i := range docs {
		if docs[i].Content, err = s.artifacts.Get(ctx, d.TenantID, docs[i].SourceID); err != nil {
			return nil, fmt.Errorf("load cited document: %w", err)
		}
	}
	return docs, nil
}

// List returns the record's shares, newest first. d must come from an
// ActionManage decision.
func (s *Service) List(ctx context.Context, d *access.Decision) ([]Share, error) {
	var out []Share
	err := s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		rows, err := tx.Query(ctx, `SELECT s.id::text, s.grant_id::text, s.created_at, s.expires_at, s.passcode_hash IS NOT NULL,
				s.left_out, s.max_failures, r.revoked_at,
				(SELECT COUNT(*) FROM share_failure f WHERE f.share_id = s.id),
				(SELECT COUNT(*) FROM share_source x WHERE x.share_id = s.id)
			FROM share s LEFT JOIN grant_revocation r ON r.grant_id = s.grant_id
			WHERE s.tenant_id = $1 AND s.patient_id = $2 ORDER BY s.created_at DESC`, d.TenantID, d.PatientID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var sh Share
			var ended sql.NullTime
			if err := rows.Scan(&sh.ShareID, &sh.GrantID, &sh.CreatedAt, &sh.ExpiresAt, &sh.Passcode, &sh.LeftOut, &sh.maxFailures,
				&ended, &sh.Failures, &sh.Documents); err != nil {
				return err
			}
			if ended.Valid {
				sh.EndedAt = &ended.Time
			}
			sh.State = state(sh, s.now())
			out = append(out, sh)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("list shares: %w", err)
	}
	if out == nil {
		out = []Share{}
	}
	return out, nil
}

func state(sh Share, now time.Time) string {
	switch {
	case sh.EndedAt != nil:
		return "ended"
	case sh.Passcode && sh.Failures >= sh.maxFailures:
		return "disabled"
	case !now.Before(sh.ExpiresAt):
		return "expired"
	}
	return "active"
}

// End stops a share from the next opening and deletes its copy. d must come
// from an ActionManage decision.
func (s *Service) End(ctx context.Context, d *access.Decision, shareID string) (*Share, error) {
	shares, err := s.List(ctx, d)
	if err != nil {
		return nil, err
	}
	for _, sh := range shares {
		if sh.ShareID != shareID {
			continue
		}
		if _, err := s.access.Revoke(ctx, d.Caller, d.PatientID, sh.GrantID); err != nil {
			return nil, err
		}
		if err := s.artifacts.Delete(ctx, d.TenantID, objectID(shareID)); err != nil {
			return nil, fmt.Errorf("delete share copy: %w", err)
		}
		now := s.now()
		sh.EndedAt, sh.State = &now, "ended"
		return &sh, nil
	}
	return nil, ErrNotFound
}

// Link is a share as found by its ID, before its passcode is checked
type Link struct {
	ShareID, TenantID, PatientID, PrincipalID string
	passcodeHash                              string
	failures, maxFailures                     int
}

// Find looks up a link by ID alone: the link is its own authority. Only that
// share's row is visible to the query.
func (s *Service) Find(ctx context.Context, shareID string) (*Link, error) {
	if s.db == nil {
		return nil, ErrNotFound
	}
	if _, err := uuid.Parse(shareID); err != nil {
		return nil, ErrNotFound
	}
	l := &Link{ShareID: shareID}
	var hash sql.NullString
	err := s.db.WithShare(ctx, shareID, func(tx db.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT tenant_id::text, patient_id::text, principal_id::text, passcode_hash, max_failures FROM share WHERE id = $1`,
			shareID).Scan(&l.TenantID, &l.PatientID, &l.PrincipalID, &hash, &l.maxFailures); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT COUNT(*) FROM share_failure WHERE share_id = $1`, shareID).Scan(&l.failures)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find share: %w", err)
	}
	l.passcodeHash = hash.String
	return l, nil
}

// Open checks the passcode, then the grant (expiry, ending, a locked record)
// through access, which logs the opening with the name the viewer typed, and
// returns the encrypted copy. The server cannot read it: the key is in the link.
func (s *Service) Open(ctx context.Context, l *Link, passcode, viewerName string) ([]byte, error) {
	if l.passcodeHash != "" {
		if l.failures >= l.maxFailures {
			return nil, ErrDisabled
		}
		if passcode == "" {
			return nil, ErrPasscodeRequired
		}
		if !checkPasscode(l.passcodeHash, passcode) {
			err := s.db.WithShare(ctx, l.ShareID, func(tx db.Tx) error {
				_, err := tx.Exec(ctx, `INSERT INTO share_failure (share_id, tenant_id) VALUES ($1, $2)`, l.ShareID, l.TenantID)
				return err
			})
			if err != nil {
				return nil, fmt.Errorf("count failed passcode: %w", err)
			}
			if l.failures+1 >= l.maxFailures {
				return nil, ErrDisabled
			}
			return nil, ErrWrongPasscode
		}
	}
	viewerName = strings.TrimSpace(viewerName)
	if len([]rune(viewerName)) > 100 {
		viewerName = string([]rune(viewerName)[:100])
	}
	_, err := s.access.Authorize(ctx, access.ShareCaller(l.PrincipalID, l.ShareID), access.ActionReadSummary,
		access.Request{PatientID: l.PatientID, Resource: "POST /v1/shares/{share_id}/open", TargetID: l.ShareID, ViewerName: viewerName})
	if errors.Is(err, access.ErrNotFound) || errors.Is(err, access.ErrForbidden) {
		return nil, ErrNotFound // expired, ended, or the record is locked
	}
	if err != nil {
		return nil, err
	}
	data, err := s.artifacts.Get(ctx, l.TenantID, objectID(l.ShareID))
	if err != nil {
		return nil, fmt.Errorf("load share copy: %w", err)
	}
	// The opening is already in the access log; the event tells the owner's apps
	err = s.db.WithTenant(ctx, l.TenantID, func(tx db.Tx) error {
		return outbox.Emit(ctx, tx, l.TenantID, &events.ShareChanged{
			Envelope: events.NewEnvelope(events.TypeShareOpened, l.TenantID, s.now()),
			Action:   events.Action{PatientID: l.PatientID, By: access.ShareCaller(l.PrincipalID, l.ShareID).ActorID},
			ShareID:  l.ShareID,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("record share opening: %w", err)
	}
	return data, nil
}

func objectID(shareID string) string { return "shares/" + shareID }

// A share copy is:
//
//	"NOEMRS01" | nonce (12 bytes) | AES-256-GCM ciphertext
//
// under the link's 32-byte key, with "noemr-share/v1|<share_id>" as additional data
const copyMagic = "NOEMRS01"

func copyAAD(shareID string) []byte { return []byte("noemr-share/v1|" + shareID) }

func sealCopy(key []byte, shareID string, plain []byte) ([]byte, error) {
	aead, err := gcm(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(copyMagic)+aead.NonceSize())
	copy(out, copyMagic)
	if _, err := rand.Read(out[len(copyMagic):]); err != nil {
		return nil, err
	}
	return aead.Seal(out, out[len(copyMagic):], plain, copyAAD(shareID)), nil
}

// OpenCopy decrypts a share copy with the link's key (what a viewer does)
func OpenCopy(key string, shareID string, sealed []byte) (*Copy, error) {
	k, err := base64.RawURLEncoding.DecodeString(key)
	if err != nil {
		return nil, ErrNotFound
	}
	aead, err := gcm(k)
	if err != nil {
		return nil, ErrNotFound
	}
	n := len(copyMagic) + aead.NonceSize()
	if len(sealed) < n || !bytes.HasPrefix(sealed, []byte(copyMagic)) {
		return nil, ErrNotFound
	}
	plain, err := aead.Open(nil, sealed[len(copyMagic):n], sealed[n:], copyAAD(shareID))
	if err != nil {
		return nil, ErrNotFound
	}
	var c Copy
	if err := json.Unmarshal(plain, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

func gcm(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("share key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Passcodes are stored as a slow hash: PBKDF2-HMAC-SHA256
const passcodeIterations = 600_000

func hashPasscode(passcode string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	sum, err := pbkdf2.Key(sha256.New, passcode, salt, passcodeIterations, 32)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", passcodeIterations, enc.EncodeToString(salt), enc.EncodeToString(sum)), nil
}

func checkPasscode(stored, passcode string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	n, err := strconv.Atoi(parts[1])
	if err != nil || n <= 0 || n > 10_000_000 {
		return false
	}
	salt, err1 := base64.RawURLEncoding.DecodeString(parts[2])
	want, err2 := base64.RawURLEncoding.DecodeString(parts[3])
	if err1 != nil || err2 != nil {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, passcode, salt, n, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}
