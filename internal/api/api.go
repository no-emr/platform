// Package api is the NoEMR platform HTTP API: tenant onboarding for platform
// operators (/v1/admin), and ingestion and record reads for tenants
// (/v1/organization, /v1/patients/..., /v1/tags). Changes to a record are
// published as events (pkg/events).
package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/ingest"
	"github.com/no-emr/platform/internal/tenant"
	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/models"
)

// TenantAdmin manages tenants and keys (implemented by tenant.Service)
type TenantAdmin interface {
	Onboard(ctx context.Context, t *models.Tenant, keyLabel string, keyScopes []string) (*tenant.Onboarded, error)
	Update(ctx context.Context, t *models.Tenant) (*models.Tenant, error)
	Get(ctx context.Context, id string) (*models.Tenant, error)
	List(ctx context.Context, limit, offset int) ([]*models.Tenant, error)
	CreateAPIKey(ctx context.Context, tenantID, label string, scopes []string) (string, *tenant.APIKey, error)
	ListAPIKeys(ctx context.Context, tenantID string) ([]tenant.APIKey, error)
	RevokeAPIKey(ctx context.Context, tenantID, keyID string) error
	RotateKey(ctx context.Context, tenantID string) (int, error)
	Delete(ctx context.Context, tenantID string) error
}

// RateLimiter counts a tenant's request, returning *tenant.LimitError over the
// limit (implemented by tenant.Limiter)
type RateLimiter interface {
	Allow(ctx context.Context, tenantID string) error
}

// Artifacts stores uploaded source documents encrypted per tenant (implemented by vault.ArtifactStore)
type Artifacts interface {
	Put(ctx context.Context, tenantID, sourceID string, data []byte, contentType string) (string, error)
	Get(ctx context.Context, tenantID, sourceID string) ([]byte, error)
}

// KeyAuthenticator resolves tenant API keys (implemented by tenant.Store)
type KeyAuthenticator interface {
	Authenticate(ctx context.Context, key string) (*tenant.Principal, error)
}

// Patients resolves and updates patients (implemented by clinical.PatientResolver)
type Patients interface {
	ResolveByIdentifier(ctx context.Context, tenantID, kind, value string) (string, bool, error)
	AddIdentifier(ctx context.Context, tenantID, patientID, kind, value string) error
	SetDemographics(ctx context.Context, tenantID, patientID, dateOfBirth, sex string) error
	Exists(ctx context.Context, tenantID, patientID string) (bool, error)
	List(ctx context.Context, tenantID string, limit, offset int) ([]clinical.PatientInfo, int, error)
}

// Sources records and reads source documents (implemented by ingest.Store)
type Sources interface {
	CreateSource(ctx context.Context, src ingest.Source) (string, error)
	GetSource(ctx context.Context, tenantID, sourceID string) (*ingest.Source, error)
	FindByChannelMessage(ctx context.Context, tenantID string, channelType models.ChannelType, channelMessageID string) (*ingest.Source, error)
	LatestExtraction(ctx context.Context, tenantID, sourceID string) (*ingest.ExtractionSummary, error)
	ListSources(ctx context.Context, tenantID, patientID string, limit, offset int) ([]ingest.DocumentInfo, int, error)
}

// FactReader reads facts of a source (implemented by clinical.PostgresFactStore)
type FactReader interface {
	QueryFacts(ctx context.Context, q clinical.FactQuery) ([]clinical.StoredFact, int, error)
}

// FactWriter stores structured facts, corrections and links (implemented by ingest.WriteService)
type FactWriter interface {
	RecordFacts(ctx context.Context, tenantID, patientID string, actor ingest.Actor, documentType, label, idempotencyKey string, facts []clinical.Fact) (*ingest.RecordResult, error)
	CorrectFact(ctx context.Context, tenantID, patientID string, actor ingest.Actor, factID string, replacement clinical.Fact, reason string) (*ingest.RecordResult, error)
	LinkFacts(ctx context.Context, tenantID, patientID string, actor ingest.Actor, sourceFactID, targetFactID, linkType, rationale string, confidence float64) (string, error)
	RetractLink(ctx context.Context, tenantID, patientID string, actor ingest.Actor, linkID, reason string) error
	ReviewFact(ctx context.Context, tenantID, patientID string, actor ingest.Actor, factID, decision string) (*ingest.Review, error)
	Reviews(ctx context.Context, tenantID, patientID, factID string) ([]ingest.Review, error)
}

// Deps are the API's collaborators
type Deps struct {
	Tenants        TenantAdmin
	Keys           KeyAuthenticator
	Access         Access
	SignIn         SignInVerifier // nil: people cannot sign in, keys only
	Patients       Patients
	Sources        Sources
	Facts          FactReader
	Records        RecordReader
	Writer         FactWriter
	Webhooks       Webhooks
	Limiter        RateLimiter // nil disables rate limiting
	Artifacts      Artifacts
	Exports        Exports // nil: exports are refused
	Imports        Imports // nil: imports are refused
	Erase          Eraser  // nil: deletion and document removal are refused
	Shares         Shares  // nil: visit summaries and shares are refused
	Inbox          Inbox   // nil: the inbox and the record's name are refused
	MaxImportBytes int64   // largest archive POST /v1/imports accepts
	Producer       bus.Publisher
	AdminTokens    []string // sha256 hex of operator tokens
	MaxUploadBytes int64
}

// Server serves the platform API
type Server struct {
	deps Deps
}

// NewServer creates the API server
func NewServer(deps Deps) *Server {
	if deps.MaxUploadBytes <= 0 {
		deps.MaxUploadBytes = 20 << 20
	}
	if deps.MaxImportBytes <= 0 {
		deps.MaxImportBytes = 256 << 20
	}
	return &Server{deps: deps}
}

// Handler returns the HTTP routes
func (s *Server) Handler() http.Handler {
	r := gin.New()
	r.Use(gin.Recovery(), requestLogger())
	r.GET("/health", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })

	admin := r.Group("/v1/admin", s.requireAdmin())
	admin.POST("/tenants", s.createTenant)
	admin.GET("/tenants", s.listTenants)
	admin.GET("/tenants/:tenant_id", s.getTenant)
	admin.PUT("/tenants/:tenant_id", s.updateTenant)
	admin.DELETE("/tenants/:tenant_id", s.deleteTenant)
	admin.POST("/tenants/:tenant_id/api-keys", s.createAPIKey)
	admin.GET("/tenants/:tenant_id/api-keys", s.listAPIKeys)
	admin.DELETE("/tenants/:tenant_id/api-keys/:key_id", s.revokeAPIKey)
	admin.POST("/tenants/:tenant_id/keys/rotate", s.rotateKey)
	admin.POST("/tenants/:tenant_id/webhooks", s.createWebhook)
	admin.GET("/tenants/:tenant_id/webhooks", s.listWebhooks)
	admin.DELETE("/tenants/:tenant_id/webhooks/:webhook_id", s.deleteWebhook)

	// Any valid key may read its own organization (clients check a key with it)
	auth := s.authenticate()
	signedIn := personOnly()
	r.GET("/v1/organization", auth, s.getOrganization)
	r.GET("/v1/me", auth, signedIn, s.getMe)
	r.GET("/v1/tags", auth, s.listTags)
	r.GET("/v1/patients", auth, s.listPatients)
	r.POST("/v1/patients", auth, s.startPatient)
	r.POST("/v1/imports", auth, signedIn, s.importRecord)
	// A share link carries its own authority: no key or sign-in
	r.POST("/v1/shares/:share_id/open", s.openShare)
	// The page a share link opens: /s/{share_id}#{key}
	r.GET("/s/:share_id", s.viewShare)
	r.GET("/viewer/:file", s.viewerAsset)

	// Every route that touches a record names it: /v1/patients/{patient_id}/...
	// s.record asks internal/access first; the handlers check nothing themselves.
	p := r.Group("/v1/patients/:patient_id", auth)
	read, status, write := s.record(access.ActionRead), s.record(access.ActionDocumentStatus), s.record(access.ActionWrite)
	p.GET("/documents", read, s.listDocuments)
	p.POST("/documents", write, s.uploadDocument)
	p.GET("/documents/:source_id", status, s.getDocument)
	p.GET("/documents/:source_id/content", read, s.getDocumentContent)
	p.GET("/facts", read, s.getFacts)
	p.POST("/facts", write, s.recordFacts)
	p.GET("/facts/:fact_id/related", read, s.getRelatedFacts)
	p.POST("/facts/:fact_id/corrections", write, s.correctFact)
	// Reviews are a person's decisions
	p.POST("/facts/:fact_id/reviews", signedIn, write, s.reviewFact)
	p.GET("/facts/:fact_id/reviews", read, s.listReviews)
	p.POST("/links", write, s.linkFacts)
	p.POST("/links/:link_id/retraction", write, s.retractLink)
	p.GET("/timeline", read, s.getTimeline)
	p.GET("/summary", read, s.getPatientSummary)
	p.GET("/visit-summary", s.record(access.ActionReadSummary), s.getVisitSummary)
	p.GET("/fhir", read, s.getFHIR)

	// Ownership, for signed-in people only; the access service checks the grant
	p.GET("/grants", signedIn, s.listGrants)
	p.POST("/grants", signedIn, s.createGrant)
	p.POST("/grants/:grant_id/revocation", signedIn, s.revokeGrant)
	p.POST("/claim/invitations", signedIn, s.inviteOwner)
	p.POST("/claim", signedIn, s.acceptClaim)
	p.POST("/claim/confirmation", signedIn, s.confirmClaim)
	p.GET("/access-log", signedIn, s.getAccessLog)

	// Leaving: the owner takes everything with them (design.md §3.6)
	exporting := s.record(access.ActionExport)
	p.POST("/exports", signedIn, exporting, s.createExport)
	p.GET("/exports/:export_id", signedIn, exporting, s.getExport)
	manage := s.record(access.ActionManage)
	p.PUT("/name", signedIn, manage, s.setName)
	p.GET("/inbox", signedIn, manage, s.listInbox)
	p.POST("/inbox/:source_id/acceptance", signedIn, manage, s.acceptHeld)
	p.GET("/shares", signedIn, manage, s.listShares)
	p.POST("/shares", signedIn, s.record(access.ActionShare), s.createShare)
	p.POST("/shares/:share_id/revocation", signedIn, manage, s.endShare)
	p.POST("/deletion", signedIn, s.record(access.ActionDelete), s.requestDeletion)
	p.DELETE("/deletion", signedIn, s.record(access.ActionCancelDeletion), s.cancelDeletion)
	p.DELETE("/documents/:source_id", signedIn, s.record(access.ActionDelete), s.removeDocument)
	return r
}

// ---------------------------------------------------------------- errors

type apiError struct {
	Code    string                 `json:"code"`
	Message string                 `json:"message"`
	Details map[string]interface{} `json:"details,omitempty"`
}

func abort(c *gin.Context, status int, code, message string, details map[string]interface{}) {
	c.AbortWithStatusJSON(status, gin.H{"error": apiError{Code: code, Message: message, Details: details}})
}

func internalError(c *gin.Context, err error) {
	logger.ErrorCtx(c.Request.Context(), "api request failed", zap.String("route", c.FullPath()), zap.Error(err))
	abort(c, http.StatusInternalServerError, "INTERNAL", "internal error", nil)
}

// ---------------------------------------------------------------- auth

func bearer(c *gin.Context) string {
	h := c.GetHeader("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
}

func (s *Server) requireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := bearer(c)
		if token == "" || len(s.deps.AdminTokens) == 0 {
			abort(c, http.StatusUnauthorized, "UNAUTHENTICATED", "operator token required", nil)
			return
		}
		sum := sha256.Sum256([]byte(token))
		got := []byte(hex.EncodeToString(sum[:]))
		for _, want := range s.deps.AdminTokens {
			if subtle.ConstantTimeCompare(got, []byte(strings.ToLower(want))) == 1 {
				c.Next()
				return
			}
		}
		abort(c, http.StatusUnauthorized, "UNAUTHENTICATED", "invalid operator token", nil)
	}
}

// getOrganization returns the organization the key belongs to and the key's scopes
func (s *Server) getOrganization(c *gin.Context) {
	p := caller(c)
	if p.IsPrincipal() {
		abort(c, http.StatusForbidden, "FORBIDDEN", "only a system key belongs to an organization; see GET /v1/patients", nil)
		return
	}
	t, err := s.deps.Tenants.Get(c.Request.Context(), p.TenantID)
	if err != nil {
		tenantError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"tenant_id": t.ID, "name": t.Name, "org_type": t.OrgType, "status": t.Status,
		"key_id": strings.TrimPrefix(p.ActorID, "key:"), "scopes": p.Scopes,
	})
}

// requestLogger logs route templates, never paths with IDs or query strings
func requestLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		fields := []zap.Field{
			zap.String("method", c.Request.Method), zap.String("route", c.FullPath()),
			zap.Int("status", c.Writer.Status()), zap.Duration("duration", time.Since(start)),
		}
		if d, ok := c.Get(decisionKey); ok {
			fields = append(fields, zap.String("tenant_id", d.(*access.Decision).TenantID))
		} else if p, ok := c.Get(callerKey); ok && p.(access.Caller).TenantID != "" {
			fields = append(fields, zap.String("tenant_id", p.(access.Caller).TenantID))
		}
		logger.Info("api request", fields...)
	}
}
