package api

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/no-emr/platform/internal/access"
)

// personOnly refuses system keys on routes for signed-in people. Keys never
// own, grant, claim or read the access log.
func personOnly() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !caller(c).IsPrincipal() {
			abort(c, http.StatusForbidden, "FORBIDDEN", "this route is for signed-in people, not system keys", nil)
			return
		}
		c.Next()
	}
}

// getMe returns the signed-in principal, whose ID an owner needs to grant access
func (s *Server) getMe(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"principal_id": caller(c).PrincipalID})
}

// startPatient adds a patient. A key finds or creates one in its organization
// by identifiers; a signed-in person starts a personal record, as its owner or
// as custodian for someone else.
func (s *Server) startPatient(c *gin.Context) {
	who := caller(c)
	if !who.IsPrincipal() {
		if err := access.KeyMay(who, access.ActionWrite); err != nil {
			accessError(c, err)
			return
		}
		s.upsertPatient(c)
		return
	}
	var req access.NewRecord
	if !bindStrict(c, &req) {
		return
	}
	rec, err := s.deps.Access.StartRecord(c.Request.Context(), who, req)
	if err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusCreated, rec)
}

func (s *Server) listGrants(c *gin.Context) {
	if !noQuery(c) {
		return
	}
	grants, err := s.deps.Access.Grants(c.Request.Context(), caller(c), c.Param("patient_id"))
	if err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"grants": grants})
}

func (s *Server) createGrant(c *gin.Context) {
	var req access.NewGrant
	if !bindStrict(c, &req) {
		return
	}
	g, err := s.deps.Access.Grant(c.Request.Context(), caller(c), c.Param("patient_id"), req)
	if err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusCreated, g)
}

func (s *Server) revokeGrant(c *gin.Context) {
	g, err := s.deps.Access.Revoke(c.Request.Context(), caller(c), c.Param("patient_id"), c.Param("grant_id"))
	if err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusCreated, g)
}

func (s *Server) getAccessLog(c *gin.Context) {
	q := &queryParams{values: c.Request.URL.Query()}
	limit, offset := page(q)
	if err := q.check(); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error(), nil)
		return
	}
	entries, total, err := s.deps.Access.AccessLog(c.Request.Context(), caller(c), c.Param("patient_id"), limit, offset)
	if err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"entries": entries, "total_count": total, "has_more": offset+len(entries) < total})
}

// inviteOwner returns a one-time claim token, shown once; the custodian gives it to the owner
func (s *Server) inviteOwner(c *gin.Context) {
	inv, err := s.deps.Access.InviteOwner(c.Request.Context(), caller(c), c.Param("patient_id"))
	if err != nil {
		accessError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusCreated, inv)
}

// ClaimRequest carries the owner's invitation token
type ClaimRequest struct {
	Token string `json:"token"`
}

func (s *Server) acceptClaim(c *gin.Context) {
	var req ClaimRequest
	if !bindStrict(c, &req) {
		return
	}
	if err := s.deps.Access.AcceptClaim(c.Request.Context(), caller(c), c.Param("patient_id"), strings.TrimSpace(req.Token)); err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"status": "accepted", "next": "the custodian confirms the claim"})
}

func (s *Server) confirmClaim(c *gin.Context) {
	g, err := s.deps.Access.ConfirmClaim(c.Request.Context(), caller(c), c.Param("patient_id"))
	if err != nil {
		accessError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"owner_grant": g})
}

// noQuery refuses any query parameter on a route that takes none
func noQuery(c *gin.Context) bool {
	if err := (&queryParams{values: c.Request.URL.Query()}).check(); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error(), nil)
		return false
	}
	return true
}
