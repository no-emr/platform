package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/no-emr/platform/internal/clinical"
	"github.com/no-emr/platform/internal/tenant"
	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/models"
	"github.com/no-emr/platform/pkg/vault"
)

// KeyRequest issues an API key
type KeyRequest struct {
	Label  string   `json:"label"`
	Scopes []string `json:"scopes"`
}

// TenantRequest creates or replaces a tenant (a care organization)
type TenantRequest struct {
	Name string `json:"name"`
	// OrgType is clinic (default), hospital, pharmacy, laboratory, care_home,
	// caregiver or individual. Set at creation; it cannot change.
	OrgType string `json:"org_type,omitempty"`
	Status  string `json:"status,omitempty"`
	// Rate limits: 0 is unlimited. Omitted, a new tenant gets the default and an
	// update keeps the current limit.
	RateLimitPerHour *int                   `json:"rate_limit_per_hour,omitempty"`
	RateLimitPerDay  *int                   `json:"rate_limit_per_day,omitempty"`
	Settings         map[string]interface{} `json:"settings,omitempty"`
	// APIKey configures the first key on create (default: label "default", scopes ingest+read)
	APIKey *KeyRequest `json:"api_key,omitempty"`
	// Patient optionally creates the first patient on create. For an individual
	// record this is the owner.
	Patient *PatientRequest `json:"patient,omitempty"`
}

// TenantView is a tenant as the admin API returns it
type TenantView struct {
	ID               string                 `json:"id"`
	Name             string                 `json:"name"`
	OrgType          string                 `json:"org_type"`
	Status           string                 `json:"status"`
	RateLimitPerHour int                    `json:"rate_limit_per_hour"`
	RateLimitPerDay  int                    `json:"rate_limit_per_day"`
	Settings         map[string]interface{} `json:"settings,omitempty"`
	CreatedAt        time.Time              `json:"created_at"`
	UpdatedAt        time.Time              `json:"updated_at"`
}

func viewTenant(t *models.Tenant) TenantView {
	return TenantView{
		ID: t.ID, Name: t.Name, OrgType: string(t.OrgType), Status: string(t.Status),
		RateLimitPerHour: t.RateLimitPerHour, RateLimitPerDay: t.RateLimitPerDay,
		Settings: t.Settings, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
}

// toTenant builds a tenant from a request; perHour and perDay are the limits the request omits
func (r TenantRequest) toTenant(id string, perHour, perDay int) *models.Tenant {
	if r.RateLimitPerHour != nil {
		perHour = *r.RateLimitPerHour
	}
	if r.RateLimitPerDay != nil {
		perDay = *r.RateLimitPerDay
	}
	return &models.Tenant{
		ID: id, Name: r.Name, OrgType: models.OrgType(r.OrgType), Status: models.TenantStatus(r.Status),
		RateLimitPerHour: perHour, RateLimitPerDay: perDay, Settings: r.Settings,
	}
}

func (s *Server) createTenant(c *gin.Context) {
	var req TenantRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body", nil)
		return
	}
	key := KeyRequest{Label: "default", Scopes: []string{tenant.ScopeIngest, tenant.ScopeRead}}
	if req.APIKey != nil {
		key = *req.APIKey
	}
	if _, err := tenant.NormalizeScopes(key.Scopes); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error(), nil)
		return
	}
	if req.Patient != nil {
		if err := req.Patient.validate(); err != nil {
			abort(c, http.StatusBadRequest, "INVALID_REQUEST", "patient: "+err.Error(), nil)
			return
		}
	}
	t := req.toTenant("", models.DefaultRateLimitPerHour, models.DefaultRateLimitPerDay)
	ctx := c.Request.Context()
	onboarded, err := s.deps.Tenants.Onboard(ctx, t, key.Label, key.Scopes)
	if err != nil {
		tenantError(c, err)
		return
	}
	resp := gin.H{
		"tenant":  viewTenant(onboarded.Tenant),
		"api_key": onboarded.APIKey, // shown once
		"key":     onboarded.Key,
	}
	if req.Patient != nil {
		// The organization exists either way; a failed patient can be retried with POST /v1/patients
		patientID, _, err := s.savePatient(ctx, onboarded.Tenant.ID, *req.Patient)
		switch {
		case err == nil:
			resp["patient_id"] = patientID
		case errors.As(err, new(*identifierConflict)), errors.Is(err, clinical.ErrPatientLimit):
			resp["patient_error"] = err.Error()
		default:
			logger.ErrorCtx(ctx, "first patient not created", zap.String("tenant_id", onboarded.Tenant.ID), zap.Error(err))
			resp["patient_error"] = "patient not created; retry with POST /v1/patients"
		}
	}
	c.JSON(http.StatusCreated, resp)
}

func (s *Server) listTenants(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	tenants, err := s.deps.Tenants.List(c.Request.Context(), limit, max(offset, 0))
	if err != nil {
		internalError(c, err)
		return
	}
	views := []TenantView{}
	for _, t := range tenants {
		views = append(views, viewTenant(t))
	}
	c.JSON(http.StatusOK, gin.H{"tenants": views})
}

func (s *Server) getTenant(c *gin.Context) {
	t, err := s.deps.Tenants.Get(c.Request.Context(), c.Param("tenant_id"))
	if err != nil {
		tenantError(c, err)
		return
	}
	c.JSON(http.StatusOK, viewTenant(t))
}

func (s *Server) updateTenant(c *gin.Context) {
	var req TenantRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body", nil)
		return
	}
	id := c.Param("tenant_id")
	current, err := s.deps.Tenants.Get(c.Request.Context(), id)
	if err != nil {
		tenantError(c, err)
		return
	}
	updated, err := s.deps.Tenants.Update(c.Request.Context(), req.toTenant(id, current.RateLimitPerHour, current.RateLimitPerDay))
	if err != nil {
		tenantError(c, err)
		return
	}
	c.JSON(http.StatusOK, viewTenant(updated))
}

// deleteTenant permanently deletes a suspended tenant and all its data
func (s *Server) deleteTenant(c *gin.Context) {
	if err := s.deps.Tenants.Delete(c.Request.Context(), c.Param("tenant_id")); err != nil {
		tenantError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) createAPIKey(c *gin.Context) {
	var req KeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body", nil)
		return
	}
	if _, err := tenant.NormalizeScopes(req.Scopes); err != nil {
		abort(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error(), nil)
		return
	}
	key, info, err := s.deps.Tenants.CreateAPIKey(c.Request.Context(), c.Param("tenant_id"), req.Label, req.Scopes)
	if err != nil {
		tenantError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"api_key": key, "key": info})
}

func (s *Server) listAPIKeys(c *gin.Context) {
	keys, err := s.deps.Tenants.ListAPIKeys(c.Request.Context(), c.Param("tenant_id"))
	if err != nil {
		tenantError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"keys": keys})
}

func (s *Server) revokeAPIKey(c *gin.Context) {
	if err := s.deps.Tenants.RevokeAPIKey(c.Request.Context(), c.Param("tenant_id"), c.Param("key_id")); err != nil {
		tenantError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) rotateKey(c *gin.Context) {
	id := c.Param("tenant_id")
	version, err := s.deps.Tenants.RotateKey(c.Request.Context(), id)
	if err != nil {
		tenantError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"tenant_id": id, "data_key_version": version})
}

func tenantError(c *gin.Context, err error) {
	var verr *tenant.ValidationError
	switch {
	case errors.Is(err, tenant.ErrActive):
		abort(c, http.StatusConflict, "TENANT_ACTIVE", "set the tenant's status to suspended before deleting it", nil)
	case errors.Is(err, tenant.ErrNoKeyManager):
		abort(c, http.StatusNotImplemented, "ENCRYPTION_NOT_CONFIGURED", "tenant encryption is not configured on this server", nil)
	case errors.Is(err, vault.ErrKeyUnavailable):
		abort(c, http.StatusServiceUnavailable, "KEY_UNAVAILABLE", "the tenant's encryption key is not available", nil)
	case errors.As(err, &verr):
		abort(c, http.StatusBadRequest, "INVALID_TENANT", verr.Message, nil)
	case errors.Is(err, tenant.ErrNotFound):
		abort(c, http.StatusNotFound, "NOT_FOUND", "tenant or key not found", nil)
	default:
		internalError(c, err)
	}
}
