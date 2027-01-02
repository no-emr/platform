package access

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/no-emr/platform/internal/outbox"
	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/events"
	"github.com/no-emr/platform/pkg/models"
)

// RecordTenants creates and removes the organization behind a personal record
// (implemented by tenant.Service)
type RecordTenants interface {
	CreateRecord(ctx context.Context) (*models.Tenant, error)
	DiscardRecord(ctx context.Context, tenantID string) error
}

// Service answers access questions and keeps grants, claims and the access log
type Service struct {
	db      db.DB
	tenants RecordTenants
	now     func() time.Time
}

// NewService creates the access service; tenants may be nil when people cannot
// start records (the MCP server)
func NewService(database db.DB, tenants RecordTenants) *Service {
	return &Service{db: database, tenants: tenants, now: time.Now}
}

// ClaimInvitationTTL is how long a claim invitation can be accepted
const ClaimInvitationTTL = 7 * 24 * time.Hour

// Request names the record and what is opened, for the access log
type Request struct {
	PatientID string
	// Resource is the route or tool, e.g. "GET /v1/patients/{patient_id}/facts" or "mcp:get_facts"
	Resource string
	// TargetID is the fact, document or link opened, if one
	TargetID string
	// ViewerName is a name typed by someone opening a share link; it is not
	// verified and is logged as given
	ViewerName string
}

// Authorize decides whether caller may do action on the record now. Every call
// checks the grant again: nothing is cached. For logged actions the access log
// entry is written first, and the action is refused if it cannot be.
func (s *Service) Authorize(ctx context.Context, caller Caller, action Action, req Request) (*Decision, error) {
	if _, err := uuid.Parse(req.PatientID); err != nil {
		return nil, ErrNotFound
	}
	d := &Decision{PatientID: req.PatientID, Caller: caller}
	if caller.IsPrincipal() {
		g, err := s.grantFor(ctx, caller.PrincipalID, req.PatientID, action)
		if err != nil {
			return nil, err
		}
		d.TenantID, d.GrantID, d.Role = g.tenantID, g.GrantID, g.Role
	} else {
		if caller.TenantID == "" {
			return nil, ErrNotFound
		}
		if !keyAllows(caller.Scopes, action) {
			return nil, ErrForbidden
		}
		d.TenantID = caller.TenantID
	}
	err := s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM patient WHERE tenant_id = $1 AND id = $2)`,
			d.TenantID, d.PatientID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		if !Logged(action) {
			return nil
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO access_log (tenant_id, patient_id, actor, grant_id, action, resource, target_id, viewer_name)
			VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, $6, NULLIF($7, ''), NULLIF($8, ''))`,
			d.TenantID, d.PatientID, caller.ActorID, d.GrantID, string(action), req.Resource, req.TargetID, req.ViewerName)
		return err
	})
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("authorize: %w", err)
	}
	return d, nil
}

// grantFor finds the principal's strongest active grant to the record that
// allows action. Run with only the principal's own grants visible, before the
// record's organization is known.
func (s *Service) grantFor(ctx context.Context, principalID, patientID string, action Action) (*Grant, error) {
	var grants []Grant
	err := s.db.WithPrincipal(ctx, principalID, func(tx db.Tx) error {
		var err error
		// A record being deleted is locked: every grant stops, except to cancel
		status := "active"
		if action == ActionCancelDeletion {
			status = "deleting"
		}
		grants, err = queryGrants(ctx, tx, `g.principal_id = $1 AND g.patient_id = $2 AND t.status = $3`, principalID, patientID, status)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("find grant: %w", err)
	}
	now := s.now()
	var active []Grant
	for _, g := range grants {
		if g.Active(now) {
			active = append(active, g)
		}
	}
	if len(active) == 0 {
		return nil, ErrNotFound
	}
	sort.Slice(active, func(i, j int) bool { return rank(active[i].Role) < rank(active[j].Role) })
	for i := range active {
		if active[i].allows(action) {
			return &active[i], nil
		}
	}
	return nil, ErrForbidden
}

const grantColumns = `g.id::text, g.tenant_id::text, g.patient_id::text, g.principal_id::text, g.role, g.scope, g.can_write,
	COALESCE(g.legal_authority, ''), g.starts_at, g.expires_at, g.granted_by, g.created_at, r.revoked_at, COALESCE(r.revoked_by, '')`

func queryGrants(ctx context.Context, tx db.Tx, where string, args ...interface{}) ([]Grant, error) {
	rows, err := tx.Query(ctx, `
		SELECT `+grantColumns+`
		FROM access_grant g
		JOIN tenants t ON t.id = g.tenant_id
		LEFT JOIN grant_revocation r ON r.grant_id = g.id
		WHERE `+where+` ORDER BY g.created_at, g.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Grant
	for rows.Next() {
		var g Grant
		var expires, revoked sql.NullTime
		if err := rows.Scan(&g.GrantID, &g.tenantID, &g.PatientID, &g.PrincipalID, &g.Role, &g.Scope, &g.CanWrite,
			&g.LegalAuthority, &g.StartsAt, &expires, &g.GrantedBy, &g.CreatedAt, &revoked, &g.RevokedBy); err != nil {
			return nil, err
		}
		if expires.Valid {
			g.ExpiresAt = &expires.Time
		}
		if revoked.Valid {
			g.RevokedAt = &revoked.Time
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// SignIn returns the principal for an issuer and subject, creating it on first
// sign-in. Runs before any record is known; principal has no RLS, like api_key.
func (s *Service) SignIn(ctx context.Context, issuer, subject string) (string, error) {
	if issuer == "" || subject == "" {
		return "", errors.New("sign in: issuer and subject are required")
	}
	var id string
	err := s.db.QueryRow(ctx, `
		INSERT INTO principal (kind, issuer, subject, last_seen_at) VALUES ('person', $1, $2, NOW())
		ON CONFLICT (issuer, subject) DO UPDATE SET last_seen_at = NOW()
		RETURNING id::text`, issuer, subject).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("sign in: %w", err)
	}
	return id, nil
}

// RecordAccess is one record a principal can open
type RecordAccess struct {
	PatientID string     `json:"patient_id"`
	GrantID   string     `json:"grant_id"`
	Role      string     `json:"role"`
	Scope     string     `json:"scope"`
	CanWrite  bool       `json:"can_write,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// Claimed is false while a custodian holds the record for its owner
	Claimed bool `json:"claimed"`
}

// Records lists the records a principal holds an active grant to, one entry
// per record (its strongest grant)
func (s *Service) Records(ctx context.Context, caller Caller) ([]RecordAccess, error) {
	if !caller.IsPrincipal() {
		return nil, ErrForbidden
	}
	var grants []Grant
	err := s.db.WithPrincipal(ctx, caller.PrincipalID, func(tx db.Tx) error {
		var err error
		grants, err = queryGrants(ctx, tx, `g.principal_id = $1 AND t.status = 'active'`, caller.PrincipalID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list records: %w", err)
	}
	now := s.now()
	best := map[string]Grant{}
	var order []string
	for _, g := range grants {
		if !g.Active(now) {
			continue
		}
		cur, seen := best[g.PatientID]
		if !seen {
			order = append(order, g.PatientID)
		}
		if !seen || rank(g.Role) < rank(cur.Role) {
			best[g.PatientID] = g
		}
	}
	out := make([]RecordAccess, 0, len(order))
	for _, pid := range order {
		g := best[pid]
		claimed, err := s.claimed(ctx, g.tenantID, pid)
		if err != nil {
			return nil, err
		}
		out = append(out, RecordAccess{PatientID: pid, GrantID: g.GrantID, Role: g.Role, Scope: g.Scope,
			CanWrite: g.CanWrite, ExpiresAt: g.ExpiresAt, Claimed: claimed})
	}
	return out, nil
}

// claimed reports whether the record has an active owner grant
func (s *Service) claimed(ctx context.Context, tenantID, patientID string) (bool, error) {
	var owned bool
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT `+activeOwnerSQL, tenantID, patientID).Scan(&owned)
	})
	if err != nil {
		return false, fmt.Errorf("check owner: %w", err)
	}
	return owned, nil
}

const activeOwnerSQL = `EXISTS (SELECT 1 FROM access_grant g
	WHERE g.tenant_id = $1 AND g.patient_id = $2 AND g.role = 'owner'
	  AND g.starts_at <= NOW() AND (g.expires_at IS NULL OR g.expires_at > NOW())
	  AND NOT EXISTS (SELECT 1 FROM grant_revocation r WHERE r.grant_id = g.id))`

// NewRecord starts a personal record
type NewRecord struct {
	// Role is owner (my own record) or custodian (for someone else)
	Role           string `json:"role"`
	DateOfBirth    string `json:"date_of_birth,omitempty"`
	Sex            string `json:"sex,omitempty"`
	LegalAuthority string `json:"legal_authority,omitempty"`
}

// StartRecord creates a personal record with the caller as its owner or
// custodian. A person owns at most one record.
func (s *Service) StartRecord(ctx context.Context, caller Caller, req NewRecord) (*RecordAccess, error) {
	if !caller.IsPrincipal() || s.tenants == nil {
		return nil, ErrForbidden
	}
	switch req.Role {
	case RoleOwner:
		if req.LegalAuthority != "" {
			return nil, &ValidationError{"legal_authority is for custodians"}
		}
	case RoleCustodian:
	default:
		return nil, &ValidationError{"role must be owner or custodian"}
	}
	if req.DateOfBirth != "" {
		if _, err := time.Parse("2006-01-02", req.DateOfBirth); err != nil {
			return nil, &ValidationError{"date_of_birth must be YYYY-MM-DD"}
		}
	}
	if req.Role == RoleOwner {
		if err := s.MayOwnNew(ctx, caller); err != nil {
			return nil, err
		}
	}
	t, err := s.tenants.CreateRecord(ctx)
	if err != nil {
		return nil, fmt.Errorf("create record: %w", err)
	}
	out := &RecordAccess{Role: req.Role, Scope: ScopeRecord, Claimed: req.Role == RoleOwner}
	err = s.db.WithTenant(ctx, t.ID, func(tx db.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO patient (tenant_id, date_of_birth, sex) VALUES ($1, NULLIF($2, '')::date, NULLIF($3, ''))
			RETURNING id::text`, t.ID, req.DateOfBirth, req.Sex).Scan(&out.PatientID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			INSERT INTO access_grant (tenant_id, patient_id, principal_id, role, legal_authority, granted_by)
			VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6) RETURNING id::text`,
			t.ID, out.PatientID, caller.PrincipalID, req.Role, strings.TrimSpace(req.LegalAuthority), caller.ActorID).Scan(&out.GrantID)
	})
	if err != nil {
		if derr := s.tenants.DiscardRecord(ctx, t.ID); derr != nil {
			return nil, fmt.Errorf("start record: %w (and removing the empty record failed: %v)", err, derr)
		}
		return nil, fmt.Errorf("start record: %w", err)
	}
	return out, nil
}

// MaxShareLife is the longest a share link may stay open
const MaxShareLife = 30 * 24 * time.Hour

// GrantShare makes the grant behind a share link: a share_link principal
// with a summary-scope viewer grant that ends at expiresAt. d must come from
// an ActionManage decision (owner or custodian).
func (s *Service) GrantShare(ctx context.Context, d *Decision, expiresAt time.Time) (principalID, grantID string, err error) {
	now := s.now()
	if !expiresAt.After(now) || expiresAt.Sub(now) > MaxShareLife {
		return "", "", &ValidationError{"expires_at must be in the future and at most 30 days ahead"}
	}
	if err := s.db.QueryRow(ctx, `INSERT INTO principal (kind) VALUES ('share_link') RETURNING id::text`).Scan(&principalID); err != nil {
		return "", "", fmt.Errorf("share principal: %w", err)
	}
	err = s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO access_grant (tenant_id, patient_id, principal_id, role, scope, starts_at, expires_at, granted_by)
			VALUES ($1, $2, $3, 'viewer', 'summary', $4, $5, $6) RETURNING id::text`,
			d.TenantID, d.PatientID, principalID, now, expiresAt, d.Caller.ActorID).Scan(&grantID)
	})
	if err != nil {
		return "", "", fmt.Errorf("share grant: %w", err)
	}
	return principalID, grantID, nil
}

// ShareCaller is the caller for someone opening a share link
func ShareCaller(principalID, shareID string) Caller {
	return Caller{PrincipalID: principalID, ActorID: "share:" + shareID}
}

// MayOwnNew refuses a caller who cannot become the owner of another record:
// keys never own, and a person owns one record
func (s *Service) MayOwnNew(ctx context.Context, caller Caller) error {
	if !caller.IsPrincipal() {
		return ErrForbidden
	}
	owns, err := s.ownsRecord(ctx, caller.PrincipalID)
	if err != nil {
		return err
	}
	if owns {
		return fmt.Errorf("%w: you already own a record", ErrConflict)
	}
	return nil
}

// AdoptImported makes the caller the owner of a record restored from an
// export. The record's old grants came with it as history only.
func (s *Service) AdoptImported(ctx context.Context, caller Caller, tenantID, patientID string) (*RecordAccess, error) {
	if err := s.MayOwnNew(ctx, caller); err != nil {
		return nil, err
	}
	out := &RecordAccess{PatientID: patientID, Role: RoleOwner, Scope: ScopeRecord, Claimed: true}
	err := s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO access_grant (tenant_id, patient_id, principal_id, role, granted_by)
			VALUES ($1, $2, $3, 'owner', $4) RETURNING id::text`,
			tenantID, patientID, caller.PrincipalID, caller.ActorID).Scan(&out.GrantID)
	})
	if err != nil {
		return nil, fmt.Errorf("grant owner: %w", err)
	}
	return out, nil
}

func (s *Service) ownsRecord(ctx context.Context, principalID string) (bool, error) {
	var grants []Grant
	err := s.db.WithPrincipal(ctx, principalID, func(tx db.Tx) error {
		var err error
		grants, err = queryGrants(ctx, tx, `g.principal_id = $1 AND g.role = 'owner'`, principalID)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("check owned records: %w", err)
	}
	for _, g := range grants {
		if g.RevokedAt == nil {
			return true, nil
		}
	}
	return false, nil
}

// NewGrant gives a principal access to a record
type NewGrant struct {
	PrincipalID string     `json:"principal_id"`
	Role        string     `json:"role"`
	Scope       string     `json:"scope,omitempty"`
	CanWrite    bool       `json:"can_write,omitempty"`
	StartsAt    *time.Time `json:"starts_at,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
}

// Grant gives access to the record. Only its owner or custodian may; a
// caregiver, viewer or app cannot pass access on.
func (s *Service) Grant(ctx context.Context, caller Caller, patientID string, req NewGrant) (*Grant, error) {
	d, err := s.Authorize(ctx, caller, ActionManage, Request{PatientID: patientID})
	if err != nil {
		return nil, err
	}
	if req.Scope == "" {
		req.Scope = ScopeRecord
	}
	now := s.now()
	starts := now
	if req.StartsAt != nil {
		starts = *req.StartsAt
	}
	switch {
	case req.Role != RoleCaregiver && req.Role != RoleViewer && req.Role != RoleApp:
		return nil, &ValidationError{"role must be caregiver, viewer or app; ownership changes hands only by claiming"}
	case req.Scope != ScopeRecord && req.Scope != ScopeSummary:
		return nil, &ValidationError{"scope must be record or summary"}
	case req.CanWrite && req.Role != RoleApp:
		return nil, &ValidationError{"can_write applies to apps only; caregivers write and viewers do not"}
	case req.Role == RoleApp && req.ExpiresAt == nil:
		return nil, &ValidationError{"an app grant needs expires_at"}
	case req.ExpiresAt != nil && !req.ExpiresAt.After(starts):
		return nil, &ValidationError{"expires_at must be after starts_at"}
	case req.ExpiresAt != nil && !req.ExpiresAt.After(now):
		return nil, &ValidationError{"expires_at must be in the future"}
	case req.PrincipalID == caller.PrincipalID:
		return nil, &ValidationError{"you cannot grant access to yourself"}
	}
	if _, err := uuid.Parse(req.PrincipalID); err != nil {
		return nil, &ValidationError{"principal_id is not a known principal"}
	}
	var id string
	err = s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO access_grant (tenant_id, patient_id, principal_id, role, scope, can_write, starts_at, expires_at, granted_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id::text`,
			d.TenantID, d.PatientID, req.PrincipalID, req.Role, req.Scope, req.CanWrite, starts, req.ExpiresAt, caller.ActorID).Scan(&id); err != nil {
			return err
		}
		return outbox.Emit(ctx, tx, d.TenantID, &events.GrantChanged{
			Envelope: events.NewEnvelope(events.TypeGrantCreated, d.TenantID, now),
			Action:   events.Action{PatientID: d.PatientID, By: caller.ActorID},
			GrantID:  id, PrincipalID: req.PrincipalID, Role: req.Role, Scope: req.Scope, ExpiresAt: req.ExpiresAt,
		})
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return nil, &ValidationError{"principal_id is not a known principal"}
	}
	if err != nil {
		return nil, fmt.Errorf("grant: %w", err)
	}
	return s.grant(ctx, d, id)
}

func (s *Service) grant(ctx context.Context, d *Decision, grantID string) (*Grant, error) {
	var grants []Grant
	err := s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		var err error
		grants, err = queryGrants(ctx, tx, `g.tenant_id = $1 AND g.patient_id = $2 AND g.id = $3`, d.TenantID, d.PatientID, grantID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read grant: %w", err)
	}
	if len(grants) == 0 {
		return nil, ErrNotFound
	}
	return &grants[0], nil
}

// Grants lists every grant to the record, ended ones included, so the owner
// sees everyone who can get in and everyone who could
func (s *Service) Grants(ctx context.Context, caller Caller, patientID string) ([]Grant, error) {
	d, err := s.Authorize(ctx, caller, ActionManage, Request{PatientID: patientID})
	if err != nil {
		return nil, err
	}
	var grants []Grant
	err = s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		var err error
		grants, err = queryGrants(ctx, tx, `g.tenant_id = $1 AND g.patient_id = $2`, d.TenantID, d.PatientID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list grants: %w", err)
	}
	if grants == nil {
		grants = []Grant{}
	}
	return grants, nil
}

// Revoke ends a grant from the next request on. The owner's grant cannot be
// ended, and a custodian's ends only by the owner claiming the record.
func (s *Service) Revoke(ctx context.Context, caller Caller, patientID, grantID string) (*Grant, error) {
	d, err := s.Authorize(ctx, caller, ActionManage, Request{PatientID: patientID})
	if err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(grantID); err != nil {
		return nil, ErrNotFound
	}
	g, err := s.grant(ctx, d, grantID)
	if err != nil {
		return nil, err
	}
	if g.Role == RoleOwner || g.Role == RoleCustodian {
		return nil, &ValidationError{"the " + g.Role + "'s grant cannot be ended here"}
	}
	if g.RevokedAt != nil {
		return nil, fmt.Errorf("%w: the grant has already ended", ErrConflict)
	}
	err = s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO grant_revocation (grant_id, tenant_id, revoked_by) VALUES ($1, $2, $3)`,
			grantID, d.TenantID, caller.ActorID); err != nil {
			return err
		}
		return emitRevoked(ctx, tx, d, caller.ActorID, g, s.now())
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return nil, fmt.Errorf("%w: the grant has already ended", ErrConflict)
	}
	if err != nil {
		return nil, fmt.Errorf("revoke: %w", err)
	}
	return s.grant(ctx, d, grantID)
}

// emitRevoked reports an ended grant: as share.revoked when it is the grant
// behind a share link, otherwise as grant.revoked
func emitRevoked(ctx context.Context, tx db.Tx, d *Decision, by string, g *Grant, now time.Time) error {
	action := events.Action{PatientID: d.PatientID, By: by}
	var shareID string
	err := tx.QueryRow(ctx, `SELECT id::text FROM share WHERE tenant_id = $1 AND grant_id::text = $2`, d.TenantID, g.GrantID).Scan(&shareID)
	switch {
	case err == nil:
		return outbox.Emit(ctx, tx, d.TenantID, &events.ShareChanged{
			Envelope: events.NewEnvelope(events.TypeShareRevoked, d.TenantID, now), Action: action,
			ShareID: shareID, GrantID: g.GrantID, Reason: events.ShareEndedByOwner,
		})
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	return outbox.Emit(ctx, tx, d.TenantID, &events.GrantChanged{
		Envelope: events.NewEnvelope(events.TypeGrantRevoked, d.TenantID, now), Action: action,
		GrantID: g.GrantID, PrincipalID: g.PrincipalID, Role: g.Role, Scope: g.Scope, ExpiresAt: g.ExpiresAt,
	})
}

// LogEntry is one read of the record
type LogEntry struct {
	Actor    string `json:"actor"`
	GrantID  string `json:"grant_id,omitempty"`
	Action   string `json:"action"`
	Resource string `json:"resource"`
	TargetID string `json:"target_id,omitempty"`
	// ViewerName is what someone opening a share link typed; not verified
	ViewerName string    `json:"viewer_name,omitempty"`
	At         time.Time `json:"at"`
}

// AccessLog returns who opened the record, newest first, and the total count
func (s *Service) AccessLog(ctx context.Context, caller Caller, patientID string, limit, offset int) ([]LogEntry, int, error) {
	d, err := s.Authorize(ctx, caller, ActionReadAccessLog, Request{PatientID: patientID})
	if err != nil {
		return nil, 0, err
	}
	out := []LogEntry{}
	total := 0
	err = s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM access_log WHERE tenant_id = $1 AND patient_id = $2`,
			d.TenantID, d.PatientID).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT actor, COALESCE(grant_id::text, ''), action, resource, COALESCE(target_id, ''), COALESCE(viewer_name, ''), at
			FROM access_log WHERE tenant_id = $1 AND patient_id = $2
			ORDER BY at DESC, id LIMIT $3 OFFSET $4`, d.TenantID, d.PatientID, limit, offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e LogEntry
			if err := rows.Scan(&e.Actor, &e.GrantID, &e.Action, &e.Resource, &e.TargetID, &e.ViewerName, &e.At); err != nil {
				return err
			}
			out = append(out, e)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, 0, fmt.Errorf("read access log: %w", err)
	}
	return out, total, nil
}

// Invitation is a one-time claim invitation; Token is returned once and never stored
type Invitation struct {
	InvitationID string    `json:"invitation_id"`
	Token        string    `json:"token"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// InviteOwner lets the custodian invite the record's owner to claim it
func (s *Service) InviteOwner(ctx context.Context, caller Caller, patientID string) (*Invitation, error) {
	d, err := s.Authorize(ctx, caller, ActionManage, Request{PatientID: patientID})
	if err != nil {
		return nil, err
	}
	if d.Role != RoleCustodian {
		return nil, fmt.Errorf("%w: only the custodian invites the owner", ErrForbidden)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("invitation token: %w", err)
	}
	inv := &Invitation{Token: "nmc_" + base64.RawURLEncoding.EncodeToString(raw), ExpiresAt: s.now().Add(ClaimInvitationTTL).UTC()}
	err = s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO claim_invitation (tenant_id, patient_id, token_hash, created_by, expires_at)
			VALUES ($1, $2, $3, $4, $5) RETURNING id::text`,
			d.TenantID, d.PatientID, hashToken(inv.Token), caller.ActorID, inv.ExpiresAt).Scan(&inv.InvitationID)
	})
	if err != nil {
		return nil, fmt.Errorf("invite owner: %w", err)
	}
	return inv, nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// AcceptClaim records that the signed-in owner accepted the invitation. The
// record changes hands only when the custodian confirms. A wrong, used or
// expired token is not found, like a record without a grant.
func (s *Service) AcceptClaim(ctx context.Context, caller Caller, patientID, token string) error {
	if !caller.IsPrincipal() {
		return ErrForbidden
	}
	if !strings.HasPrefix(token, "nmc_") {
		return ErrNotFound
	}
	var id, tenantID, invPatient string
	var expires time.Time
	var accepted bool
	err := s.db.WithClaimToken(ctx, hashToken(token), func(tx db.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id::text, tenant_id::text, patient_id::text, expires_at, accepted_by IS NOT NULL
			FROM claim_invitation WHERE token_hash = $1`, hashToken(token)).Scan(&id, &tenantID, &invPatient, &expires, &accepted)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("find invitation: %w", err)
	}
	if invPatient != patientID || accepted || !expires.After(s.now()) {
		return ErrNotFound
	}
	err = s.db.WithTenant(ctx, tenantID, func(tx db.Tx) error {
		var custodian bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM access_grant g
			WHERE g.tenant_id = $1 AND g.patient_id = $2 AND g.principal_id = $3 AND g.role = 'custodian'
			  AND NOT EXISTS (SELECT 1 FROM grant_revocation r WHERE r.grant_id = g.id))`,
			tenantID, patientID, caller.PrincipalID).Scan(&custodian); err != nil {
			return err
		}
		if custodian {
			return fmt.Errorf("%w: the custodian cannot accept their own invitation", ErrForbidden)
		}
		res, err := tx.Exec(ctx, `UPDATE claim_invitation SET accepted_by = $2, accepted_at = NOW()
			WHERE id = $1 AND accepted_by IS NULL`, id, caller.PrincipalID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return ErrNotFound
		}
		return nil
	})
	if errors.Is(err, ErrForbidden) || errors.Is(err, ErrNotFound) {
		return err
	}
	if err != nil {
		return fmt.Errorf("accept claim: %w", err)
	}
	return nil
}

// ConfirmClaim hands the record to the principal who accepted the custodian's
// latest invitation: the owner's grant starts and every custodian grant ends.
func (s *Service) ConfirmClaim(ctx context.Context, caller Caller, patientID string) (*Grant, error) {
	d, err := s.Authorize(ctx, caller, ActionManage, Request{PatientID: patientID})
	if err != nil {
		return nil, err
	}
	if d.Role != RoleCustodian {
		return nil, fmt.Errorf("%w: only the custodian confirms a claim", ErrForbidden)
	}
	var ownerGrant string
	err = s.db.WithTenant(ctx, d.TenantID, func(tx db.Tx) error {
		// Serialize ownership changes to this record
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('claim:' || $1))`, d.PatientID); err != nil {
			return err
		}
		var owned bool
		if err := tx.QueryRow(ctx, `SELECT `+activeOwnerSQL, d.TenantID, d.PatientID).Scan(&owned); err != nil {
			return err
		}
		if owned {
			return fmt.Errorf("%w: the record already has an owner", ErrConflict)
		}
		var invitation, owner string
		err := tx.QueryRow(ctx, `
			SELECT id::text, accepted_by::text FROM claim_invitation
			WHERE tenant_id = $1 AND patient_id = $2 AND accepted_by IS NOT NULL AND confirmed_at IS NULL
			ORDER BY accepted_at DESC LIMIT 1`, d.TenantID, d.PatientID).Scan(&invitation, &owner)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: no invitation has been accepted", ErrConflict)
		}
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO access_grant (tenant_id, patient_id, principal_id, role, granted_by)
			VALUES ($1, $2, $3, 'owner', $4) RETURNING id::text`, d.TenantID, d.PatientID, owner, caller.ActorID).Scan(&ownerGrant); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO grant_revocation (grant_id, tenant_id, revoked_by)
			SELECT g.id, g.tenant_id, $3 FROM access_grant g
			WHERE g.tenant_id = $1 AND g.patient_id = $2 AND g.role = 'custodian'
			  AND NOT EXISTS (SELECT 1 FROM grant_revocation r WHERE r.grant_id = g.id)`,
			d.TenantID, d.PatientID, caller.ActorID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE claim_invitation SET confirmed_at = NOW() WHERE id = $1`, invitation)
		return err
	})
	if errors.Is(err, ErrConflict) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("confirm claim: %w", err)
	}
	return s.grant(ctx, d, ownerGrant)
}
