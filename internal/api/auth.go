package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/tenant"
)

// Access decides who may do what with a record (implemented by access.Service)
type Access interface {
	Authorize(ctx context.Context, caller access.Caller, action access.Action, req access.Request) (*access.Decision, error)
	SignIn(ctx context.Context, issuer, subject string) (string, error)
	Records(ctx context.Context, caller access.Caller) ([]access.RecordAccess, error)
	StartRecord(ctx context.Context, caller access.Caller, req access.NewRecord) (*access.RecordAccess, error)
	Grant(ctx context.Context, caller access.Caller, patientID string, req access.NewGrant) (*access.Grant, error)
	Grants(ctx context.Context, caller access.Caller, patientID string) ([]access.Grant, error)
	Revoke(ctx context.Context, caller access.Caller, patientID, grantID string) (*access.Grant, error)
	AccessLog(ctx context.Context, caller access.Caller, patientID string, limit, offset int) ([]access.LogEntry, int, error)
	InviteOwner(ctx context.Context, caller access.Caller, patientID string) (*access.Invitation, error)
	AcceptClaim(ctx context.Context, caller access.Caller, patientID, token string) error
	ConfirmClaim(ctx context.Context, caller access.Caller, patientID string) (*access.Grant, error)
}

// SignInVerifier checks sign-in tokens from the configured issuers (implemented by access.Verifier)
type SignInVerifier interface {
	Verify(ctx context.Context, raw string) (*access.Identity, error)
}

const (
	callerKey   = "caller"
	decisionKey = "decision"
)

// authenticate accepts a system key (nmr_...) or, when sign-in is configured,
// a token from a configured OpenID Connect issuer. It decides nothing about
// records: s.record and the access service do.
func (s *Server) authenticate() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := bearer(c)
		if token == "" {
			abort(c, http.StatusUnauthorized, "UNAUTHENTICATED", "a system key or sign-in token is required", nil)
			return
		}
		ctx := c.Request.Context()
		if s.deps.SignIn != nil && access.LooksLikeToken(token) {
			id, err := s.deps.SignIn.Verify(ctx, token)
			if err != nil {
				abort(c, http.StatusUnauthorized, "UNAUTHENTICATED", "invalid sign-in token", nil)
				return
			}
			principalID, err := s.deps.Access.SignIn(ctx, id.Issuer, id.Subject)
			if err != nil {
				internalError(c, err)
				return
			}
			who := access.Person(principalID)
			who.SignedInAt = id.AuthenticatedAt
			c.Set(callerKey, who)
			c.Next()
			return
		}
		p, err := s.deps.Keys.Authenticate(ctx, token)
		if errors.Is(err, tenant.ErrNotFound) {
			abort(c, http.StatusUnauthorized, "UNAUTHENTICATED", "invalid API key", nil)
			return
		}
		if err != nil {
			internalError(c, err)
			return
		}
		c.Set(callerKey, access.Key("key:"+p.KeyID, p.TenantID, p.Scopes))
		if !s.allowRate(c, p.TenantID) {
			return
		}
		c.Next()
	}
}

// record asks the access service whether the caller may do action on the
// record the route names, and stores the decision for the handler. Reads are
// written to the access log first; a read that cannot be logged is refused.
func (s *Server) record(action access.Action) gin.HandlerFunc {
	return func(c *gin.Context) {
		who := caller(c)
		target := c.Param("fact_id") + c.Param("source_id") + c.Param("link_id") + c.Param("export_id") + c.Param("share_id")
		d, err := s.deps.Access.Authorize(c.Request.Context(), who, action, access.Request{
			PatientID: c.Param("patient_id"), Resource: c.Request.Method + " " + openAPIPath(c.FullPath()), TargetID: target})
		if err != nil {
			accessError(c, err)
			return
		}
		c.Set(decisionKey, d)
		// Keys were counted when they authenticated; a person counts against the record
		if who.IsPrincipal() && !s.allowRate(c, d.TenantID) {
			return
		}
		c.Next()
	}
}

// openAPIPath writes a route template as in openapi.json: {patient_id}, not :patient_id
func openAPIPath(route string) string {
	parts := strings.Split(route, "/")
	for i, p := range parts {
		if strings.HasPrefix(p, ":") {
			parts[i] = "{" + p[1:] + "}"
		}
	}
	return strings.Join(parts, "/")
}

func (s *Server) allowRate(c *gin.Context, tenantID string) bool {
	if s.deps.Limiter == nil {
		return true
	}
	var limit *tenant.LimitError
	err := s.deps.Limiter.Allow(c.Request.Context(), tenantID)
	if errors.As(err, &limit) {
		c.Header("Retry-After", strconv.Itoa(limit.Seconds()))
		abort(c, http.StatusTooManyRequests, "RATE_LIMITED", limit.Error(),
			map[string]interface{}{"period": limit.Period, "retry_after_seconds": limit.Seconds()})
		return false
	}
	if err != nil {
		internalError(c, err)
		return false
	}
	return true
}

func caller(c *gin.Context) access.Caller {
	v, _ := c.Get(callerKey)
	return v.(access.Caller)
}

func decision(c *gin.Context) *access.Decision {
	v, _ := c.Get(decisionKey)
	return v.(*access.Decision)
}

// restActor is the provenance of a write made through the HTTP API
func restActor(c *gin.Context) ingest.Actor { return decision(c).Actor(ingest.OriginAPI) }

// accessError maps access errors. A record the caller has no grant to is not
// found, exactly like a record that does not exist.
func accessError(c *gin.Context, err error) {
	var verr *access.ValidationError
	switch {
	case errors.Is(err, access.ErrNotFound):
		abort(c, http.StatusNotFound, "PATIENT_NOT_FOUND", "patient not found", nil)
	case errors.Is(err, access.ErrForbidden):
		abort(c, http.StatusForbidden, "FORBIDDEN", "this credential may not do this with the record", nil)
	case errors.Is(err, access.ErrConflict):
		abort(c, http.StatusConflict, "CONFLICT", strings.TrimPrefix(err.Error(), access.ErrConflict.Error()+": "), nil)
	case errors.As(err, &verr):
		abort(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", verr.Message, nil)
	default:
		internalError(c, err)
	}
}
