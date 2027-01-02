package api

import (
	"context"
	"errors"

	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/share"
)

// Shares builds visit summaries and share links (internal/share)
type Shares interface {
	VisitSummary(ctx context.Context, tenantID, patientID string) (*share.Summary, error)
	Create(ctx context.Context, d *access.Decision, req share.NewShare) (*share.Created, error)
	List(ctx context.Context, d *access.Decision) ([]share.Share, error)
	End(ctx context.Context, d *access.Decision, shareID string) (*share.Share, error)
	Find(ctx context.Context, shareID string) (*share.Link, error)
	Open(ctx context.Context, l *share.Link, passcode, viewerName string) ([]byte, error)
}

func (s *Server) sharesOn(c *gin.Context) bool {
	if s.deps.Shares == nil {
		abort(c, http.StatusServiceUnavailable, "SHARES_UNAVAILABLE", "visit summaries and shares are not configured on this host", nil)
		return false
	}
	return true
}

// getVisitSummary returns the one-page summary built by code from current facts
func (s *Server) getVisitSummary(c *gin.Context) {
	if !noQuery(c) || !s.sharesOn(c) {
		return
	}
	d := decision(c)
	out, err := s.deps.Shares.VisitSummary(c.Request.Context(), d.TenantID, d.PatientID)
	if err != nil {
		internalError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

// createShare freezes the visit summary for one link; the key is returned once
func (s *Server) createShare(c *gin.Context) {
	if !s.sharesOn(c) {
		return
	}
	var req share.NewShare
	if !bindStrict(c, &req) {
		return
	}
	out, err := s.deps.Shares.Create(c.Request.Context(), decision(c), req)
	if err != nil {
		shareError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusCreated, out)
}

func (s *Server) listShares(c *gin.Context) {
	if !noQuery(c) || !s.sharesOn(c) {
		return
	}
	out, err := s.deps.Shares.List(c.Request.Context(), decision(c))
	if err != nil {
		shareError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"shares": out})
}

func (s *Server) endShare(c *gin.Context) {
	if !s.sharesOn(c) {
		return
	}
	out, err := s.deps.Shares.End(c.Request.Context(), decision(c), c.Param("share_id"))
	if err != nil {
		shareError(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

type openRequest struct {
	Passcode   string `json:"passcode"`
	ViewerName string `json:"viewer_name"`
}

// openShare is the one route without a key or sign-in: the link is its own
// authority. It returns the encrypted copy, which only the link's key opens.
func (s *Server) openShare(c *gin.Context) {
	if !s.sharesOn(c) {
		return
	}
	var req openRequest
	if c.Request.ContentLength != 0 && !bindStrict(c, &req) {
		return
	}
	ctx := c.Request.Context()
	link, err := s.deps.Shares.Find(ctx, c.Param("share_id"))
	if err != nil {
		shareError(c, err)
		return
	}
	// Guessing passcodes costs the record's rate limit
	if !s.allowRate(c, link.TenantID) {
		return
	}
	data, err := s.deps.Shares.Open(ctx, link, req.Passcode, req.ViewerName)
	if err != nil {
		shareError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "application/octet-stream", data)
}

func shareError(c *gin.Context, err error) {
	var verr *share.ValidationError
	switch {
	case errors.Is(err, share.ErrNotFound):
		abort(c, http.StatusNotFound, "SHARE_NOT_FOUND", "this link does not exist, has expired or has been ended", nil)
	case errors.Is(err, share.ErrPasscodeRequired):
		abort(c, http.StatusUnauthorized, "PASSCODE_REQUIRED", "this link needs a passcode", nil)
	case errors.Is(err, share.ErrWrongPasscode):
		abort(c, http.StatusUnauthorized, "WRONG_PASSCODE", "wrong passcode", nil)
	case errors.Is(err, share.ErrDisabled):
		abort(c, http.StatusGone, "SHARE_DISABLED", err.Error(), nil)
	case errors.As(err, &verr):
		abort(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", verr.Message, nil)
	default:
		accessError(c, err)
	}
}
