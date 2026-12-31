package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/inbox"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/mcp"
)

// Inbox keeps the record's name and its held documents (internal/inbox)
type Inbox interface {
	SetName(ctx context.Context, d *access.Decision, name string) error
	List(ctx context.Context, d *access.Decision) ([]inbox.Item, error)
	Accept(ctx context.Context, d *access.Decision, sourceID string) (*inbox.Accepted, error)
}

func (s *Server) inboxOn(c *gin.Context) bool {
	if s.deps.Inbox == nil {
		abort(c, http.StatusServiceUnavailable, "INBOX_UNAVAILABLE", "the inbox is not configured on this host", nil)
		return false
	}
	return true
}

type nameRequest struct {
	Name string `json:"name"`
}

// setName stores the record's name, used only for the wrong-person check
func (s *Server) setName(c *gin.Context) {
	if !s.inboxOn(c) {
		return
	}
	var req nameRequest
	if !bindStrict(c, &req) {
		return
	}
	if err := s.deps.Inbox.SetName(c.Request.Context(), decision(c), req.Name); err != nil {
		inboxError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) listInbox(c *gin.Context) {
	if !noQuery(c) || !s.inboxOn(c) {
		return
	}
	items, err := s.deps.Inbox.List(c.Request.Context(), decision(c))
	if err != nil {
		inboxError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// acceptHeld releases a held document and queues it for extraction. After a
// wrong-person hold, the owner's acceptance confirms the name.
func (s *Server) acceptHeld(c *gin.Context) {
	if !s.inboxOn(c) {
		return
	}
	sourceID := c.Param("source_id")
	if _, err := uuid.Parse(sourceID); err != nil {
		inboxError(c, inbox.ErrNotFound)
		return
	}
	d := decision(c)
	a, err := s.deps.Inbox.Accept(c.Request.Context(), d, sourceID)
	if err != nil {
		inboxError(c, err)
		return
	}
	src := ingest.Source{ID: a.SourceID, TenantID: d.TenantID, PatientID: d.PatientID, MimeType: a.MimeType,
		SizeBytes: a.SizeBytes, ReceivedAt: a.ReceivedAt}
	// The caption of a held document is not kept, so none is sent
	if err := s.queue(c.Request.Context(), src, a.TypeHint, "", a.ClientRef, a.Reason == inbox.ReasonWrongPerson); err != nil {
		internalError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"source_id": a.SourceID, "status": ingest.StatusPending})
}

func inboxError(c *gin.Context, err error) {
	var verr *inbox.ValidationError
	switch {
	case errors.Is(err, inbox.ErrNotFound):
		abort(c, http.StatusNotFound, "DOCUMENT_NOT_FOUND", "document not found", nil)
	case errors.Is(err, inbox.ErrNotHeld):
		abort(c, http.StatusConflict, "NOT_HELD", "the document is not in the inbox", nil)
	case errors.As(err, &verr):
		abort(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", verr.Message, nil)
	default:
		accessError(c, err)
	}
}

type reviewRequest struct {
	Decision string `json:"decision"`
}

// reviewFact appends a person's decision about a fact: confirmed or rejected
func (s *Server) reviewFact(c *gin.Context) {
	factID := c.Param("fact_id")
	if _, err := uuid.Parse(factID); err != nil {
		abort(c, http.StatusNotFound, mcp.CodeFactNotFound, "fact not found", nil)
		return
	}
	var req reviewRequest
	if !bindStrict(c, &req) {
		return
	}
	d := decision(c)
	out, err := s.deps.Writer.ReviewFact(c.Request.Context(), d.TenantID, d.PatientID, restActor(c), factID, req.Decision)
	if err != nil {
		writeError(c, err, "fact")
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (s *Server) listReviews(c *gin.Context) {
	if !noQuery(c) {
		return
	}
	factID := c.Param("fact_id")
	if _, err := uuid.Parse(factID); err != nil {
		abort(c, http.StatusNotFound, mcp.CodeFactNotFound, "fact not found", nil)
		return
	}
	d := decision(c)
	out, err := s.deps.Writer.Reviews(c.Request.Context(), d.TenantID, d.PatientID, factID)
	if err != nil {
		internalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"reviews": out})
}
