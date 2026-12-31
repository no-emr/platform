// Package access decides whether a caller may do an action on a record now,
// and writes the access log. The HTTP API and the MCP server both call
// Authorize before any service; neither checks roles or scopes itself.
//
// Callers are either system keys (and the local stdio session), which reach
// one organization's records through their scopes, or principals (people and
// apps signed in through OpenID Connect), which reach a record through an
// active grant. design.md §3.2 to §3.4.
package access

import (
	"errors"
	"slices"
	"time"

	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/tenant"
)

// ErrNotFound is returned for a missing record and for a record the caller has
// no grant to, alike: naming a record without a grant gives nothing away
var ErrNotFound = errors.New("access: record not found")

// ErrForbidden is returned when the caller can open the record but not do this
var ErrForbidden = errors.New("access: not allowed")

// ErrConflict is returned when the record's state does not allow the change
var ErrConflict = errors.New("access: conflict")

// ValidationError is a request that can never succeed as written
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

// Action is what a caller wants to do with a record
type Action string

const (
	// ActionRead opens the record: facts, views, documents and originals
	ActionRead Action = "read"
	// ActionDocumentStatus reads one document's status and facts (ingest keys may)
	ActionDocumentStatus Action = "document_status"
	// ActionWrite adds documents and facts, corrects facts and changes links
	ActionWrite Action = "write"
	// ActionManage grants and ends access and hands the record to its owner
	ActionManage Action = "manage"
	// ActionReadAccessLog reads who opened the record
	ActionReadAccessLog Action = "read_access_log"
	// ActionReadSummary reads the visit summary: the one thing a summary-scope
	// grant (and a share link) allows
	ActionReadSummary Action = "read_summary"
	// ActionExport writes the whole record to an archive and downloads it
	ActionExport Action = "export"
	// ActionShare builds a share copy from the record's facts; only owners and
	// custodians may, and it is logged as a read
	ActionShare Action = "share"
	// ActionDelete requests deletion of the record, or removes one document
	ActionDelete Action = "delete"
	// ActionCancelDeletion stops a requested deletion during its window; it is
	// the only action allowed on a record that is being deleted
	ActionCancelDeletion Action = "cancel_deletion"
)

// Logged reports whether an action reads clinical content and so is written to
// the access log before it may proceed
func Logged(a Action) bool {
	return a == ActionRead || a == ActionDocumentStatus || a == ActionExport || a == ActionShare || a == ActionReadSummary
}

// Roles of a grant (design.md §3.2)
const (
	RoleOwner     = "owner"
	RoleCustodian = "custodian"
	RoleCaregiver = "caregiver"
	RoleViewer    = "viewer"
	RoleApp       = "app"
)

// Scopes of a grant: everything, or the visit summary only
const (
	ScopeRecord  = "record"
	ScopeSummary = "summary"
)

// OriginPerson marks facts and links written by a signed-in person
const OriginPerson = "person"

// Caller is an authenticated request
type Caller struct {
	// PrincipalID is set for a signed-in person or app
	PrincipalID string
	// ActorID is recorded on writes and in the access log: principal:<id>,
	// key:<id>, token:<hash prefix> or stdio. Never personal data.
	ActorID string
	// TenantID and Scopes are set for system keys and local sessions, which
	// reach only their own organization's records
	TenantID string
	Scopes   []string
	// SignedInAt is when the person last authenticated to their sign-in
	// provider (auth_time, else the token's issue time); zero for keys
	SignedInAt time.Time
}

// Person returns the caller for a signed-in principal
func Person(principalID string) Caller {
	return Caller{PrincipalID: principalID, ActorID: "principal:" + principalID}
}

// Key returns the caller for a system key or local session
func Key(actorID, tenantID string, scopes []string) Caller {
	return Caller{ActorID: actorID, TenantID: tenantID, Scopes: scopes}
}

// IsPrincipal reports whether the caller signed in, rather than using a key
func (c Caller) IsPrincipal() bool { return c.PrincipalID != "" }

// Decision is a permitted action on one record
type Decision struct {
	TenantID  string
	PatientID string
	// GrantID and Role are set for principals
	GrantID string
	Role    string
	Caller  Caller
}

// Actor is the write provenance for this decision. keyOrigin is used for keys
// without the clinician scope: api over REST, agent over MCP.
func (d *Decision) Actor(keyOrigin string) ingest.Actor {
	switch {
	case d.Caller.IsPrincipal() && d.Role == RoleApp:
		return ingest.Actor{ID: d.Caller.ActorID, Origin: ingest.OriginAgent}
	case d.Caller.IsPrincipal():
		return ingest.Actor{ID: d.Caller.ActorID, Origin: OriginPerson}
	case tenant.HasScope(d.Caller.Scopes, tenant.ScopeClinician):
		return ingest.Actor{ID: d.Caller.ActorID, Origin: ingest.OriginClinician}
	}
	return ingest.Actor{ID: d.Caller.ActorID, Origin: keyOrigin}
}

// keyAllows maps system key scopes to actions. Keys never manage access.
func keyAllows(scopes []string, a Action) bool {
	switch a {
	case ActionRead, ActionReadSummary:
		return tenant.HasScope(scopes, tenant.ScopeRead)
	case ActionDocumentStatus:
		return tenant.HasScope(scopes, tenant.ScopeRead) || tenant.HasScope(scopes, tenant.ScopeIngest)
	case ActionWrite:
		return tenant.HasScope(scopes, tenant.ScopeIngest) || tenant.HasScope(scopes, tenant.ScopeWrite)
	}
	return false
}

// KeyMay checks a system key's scopes for an action across its organization
// rather than on one record, such as listing or adding patients
func KeyMay(c Caller, a Action) error {
	if c.IsPrincipal() || c.TenantID == "" || !keyAllows(c.Scopes, a) {
		return ErrForbidden
	}
	return nil
}

// KeyScopes lists the key scopes that allow an action, any one being enough
func KeyScopes(a Action) []string {
	var out []string
	for _, s := range []string{tenant.ScopeIngest, tenant.ScopeRead, tenant.ScopeWrite, tenant.ScopeClinician} {
		if keyAllows([]string{s}, a) {
			out = append(out, s)
		}
	}
	return out
}

// Grant is one row of access_grant with its revocation, if any
type Grant struct {
	GrantID        string     `json:"grant_id"`
	PatientID      string     `json:"patient_id"`
	PrincipalID    string     `json:"principal_id"`
	Role           string     `json:"role"`
	Scope          string     `json:"scope"`
	CanWrite       bool       `json:"can_write"`
	LegalAuthority string     `json:"legal_authority,omitempty"`
	StartsAt       time.Time  `json:"starts_at"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	GrantedBy      string     `json:"granted_by"`
	CreatedAt      time.Time  `json:"created_at"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	RevokedBy      string     `json:"revoked_by,omitempty"`
	tenantID       string
}

// Active reports whether the grant is in force at now
func (g *Grant) Active(now time.Time) bool {
	return g.RevokedAt == nil && !g.StartsAt.After(now) && (g.ExpiresAt == nil || g.ExpiresAt.After(now))
}

// allows maps a grant's role, scope and write flag to actions (design.md §3.2)
func (g *Grant) allows(a Action) bool {
	if g.Scope != ScopeRecord {
		return a == ActionReadSummary // summary grants open only the visit summary
	}
	switch g.Role {
	case RoleOwner, RoleCustodian:
		return true
	case RoleCaregiver:
		return slices.Contains([]Action{ActionRead, ActionReadSummary, ActionDocumentStatus, ActionWrite}, a)
	case RoleViewer:
		return a == ActionRead || a == ActionReadSummary || a == ActionDocumentStatus
	case RoleApp:
		return a == ActionRead || a == ActionReadSummary || a == ActionDocumentStatus || (a == ActionWrite && g.CanWrite)
	}
	return false
}

// rank orders roles from most to least rights, to pick among several grants
func rank(role string) int {
	return slices.Index([]string{RoleOwner, RoleCustodian, RoleCaregiver, RoleApp, RoleViewer}, role)
}
