package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/no-emr/platform/internal/webhook"
)

// Webhooks manages the endpoints that receive a tenant's events (implemented by webhook.Store)
type Webhooks interface {
	Create(ctx context.Context, tenantID, url, label string, eventTypes []string) (*webhook.Webhook, string, error)
	List(ctx context.Context, tenantID string) ([]webhook.Webhook, error)
	Delete(ctx context.Context, tenantID, webhookID string) error
}

// WebhookRequest registers a webhook
type WebhookRequest struct {
	URL   string `json:"url"`
	Label string `json:"label,omitempty"`
	// EventTypes to send (pkg/events.Types); every type when omitted
	EventTypes []string `json:"event_types,omitempty"`
}

func (s *Server) createWebhook(c *gin.Context) {
	tenantID, ok := s.requireTenant(c)
	if !ok {
		return
	}
	var req WebhookRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body", nil)
		return
	}
	hook, secret, err := s.deps.Webhooks.Create(c.Request.Context(), tenantID, req.URL, req.Label, req.EventTypes)
	if err != nil {
		webhookError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"webhook": hook, "secret": secret}) // shown once
}

func (s *Server) listWebhooks(c *gin.Context) {
	tenantID, ok := s.requireTenant(c)
	if !ok {
		return
	}
	hooks, err := s.deps.Webhooks.List(c.Request.Context(), tenantID)
	if err != nil {
		webhookError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"webhooks": hooks})
}

func (s *Server) deleteWebhook(c *gin.Context) {
	tenantID, ok := s.requireTenant(c)
	if !ok {
		return
	}
	if err := s.deps.Webhooks.Delete(c.Request.Context(), tenantID, c.Param("webhook_id")); err != nil {
		webhookError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// requireTenant checks that the tenant in the path exists
func (s *Server) requireTenant(c *gin.Context) (string, bool) {
	id, err := uuid.Parse(c.Param("tenant_id"))
	if err != nil {
		abort(c, http.StatusNotFound, "NOT_FOUND", "tenant not found", nil)
		return "", false
	}
	t, err := s.deps.Tenants.Get(c.Request.Context(), id.String())
	if err != nil {
		tenantError(c, err)
		return "", false
	}
	return t.ID, true
}

func webhookError(c *gin.Context, err error) {
	var verr *webhook.ValidationError
	switch {
	case errors.As(err, &verr):
		abort(c, http.StatusBadRequest, "INVALID_WEBHOOK", verr.Message, nil)
	case errors.Is(err, webhook.ErrNotFound):
		abort(c, http.StatusNotFound, "NOT_FOUND", "tenant or webhook not found", nil)
	default:
		tenantError(c, err)
	}
}
