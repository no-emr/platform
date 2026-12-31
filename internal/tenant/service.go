package tenant

import (
	"context"
	"errors"
	"fmt"

	"go.uber.org/zap"

	"github.com/no-emr/platform/pkg/logger"
	"github.com/no-emr/platform/pkg/models"
)

// KeyManager manages a tenant's encryption keys (implemented by vault.Vault)
type KeyManager interface {
	EnsureTenantKeys(ctx context.Context, tenantID string) error
	RotateDataKey(ctx context.Context, tenantID string) (int, error)
	// Forget drops the tenant's keys from memory
	Forget(tenantID string)
}

// ArtifactDeleter removes a tenant's stored documents (implemented by vault.ArtifactStore)
type ArtifactDeleter interface {
	DeleteTenant(ctx context.Context, tenantID string, legacyIDs []string) error
}

// ErrActive is returned when deleting a tenant that is still active
var ErrActive = errors.New("tenant: active; suspend it before deleting")

// ErrNoArtifacts is returned for a deletion when document storage is not configured
var ErrNoArtifacts = errors.New("tenant: document storage is not configured")

// ErrNoKeyManager is returned for key operations when encryption is not configured
var ErrNoKeyManager = errors.New("tenant: key management is not configured")

// Service onboards and updates tenants
type Service struct {
	store     *Store
	keys      KeyManager
	artifacts ArtifactDeleter
}

// NewService creates the onboarding service
func NewService(store *Store) *Service {
	return &Service{store: store}
}

// WithKeys enables tenant key management
func (s *Service) WithKeys(keys KeyManager) *Service {
	s.keys = keys
	return s
}

// WithArtifacts enables tenant deletion
func (s *Service) WithArtifacts(a ArtifactDeleter) *Service {
	s.artifacts = a
	return s
}

// Delete permanently removes a suspended or inactive tenant: its stored
// documents, then every row it owns, including its encryption keys. If it fails
// midway the tenant still exists and the call can be repeated. Backups and
// messages already on the bus are not touched.
func (s *Service) Delete(ctx context.Context, tenantID string) error {
	if s.artifacts == nil {
		return ErrNoArtifacts
	}
	t, err := s.store.Get(ctx, tenantID)
	if err != nil {
		return err
	}
	if t.Status == models.TenantStatusActive {
		return ErrActive
	}
	legacy, err := s.store.legacyArtifacts(ctx, t.ID)
	if err != nil {
		return err
	}
	if err := s.artifacts.DeleteTenant(ctx, t.ID, legacy); err != nil {
		return err
	}
	if err := s.store.delete(ctx, t.ID); err != nil {
		return err
	}
	if s.keys != nil {
		s.keys.Forget(t.ID)
	}
	logger.InfoCtx(ctx, "tenant deleted", zap.String("tenant_id", t.ID), zap.String("org_type", string(t.OrgType)))
	return nil
}

// Store exposes the underlying store
func (s *Service) Store() *Store { return s.store }

// RotateKey creates a new data key version for the tenant
func (s *Service) RotateKey(ctx context.Context, tenantID string) (int, error) {
	if s.keys == nil {
		return 0, ErrNoKeyManager
	}
	if _, err := s.store.Get(ctx, tenantID); err != nil {
		return 0, err
	}
	return s.keys.RotateDataKey(ctx, tenantID)
}

// Onboarded is the result of onboarding: the tenant and its first API key (plaintext, shown once)
type Onboarded struct {
	Tenant *models.Tenant
	APIKey string
	Key    *APIKey
}

// Onboard creates a tenant and issues its first API key
func (s *Service) Onboard(ctx context.Context, t *models.Tenant, keyLabel string, keyScopes []string) (*Onboarded, error) {
	applyDefaults(t)
	if err := validate(t); err != nil {
		return nil, err
	}
	if err := checkScopes(t.OrgType, keyScopes); err != nil {
		return nil, err
	}
	created, err := s.store.Create(ctx, t)
	if err != nil {
		return nil, err
	}
	if s.keys != nil {
		if err := s.keys.EnsureTenantKeys(ctx, created.ID); err != nil {
			return nil, fmt.Errorf("create tenant keys: %w", err)
		}
	}
	key, info, err := s.store.CreateAPIKey(ctx, created.ID, keyLabel, keyScopes)
	if err != nil {
		return nil, err
	}
	logger.InfoCtx(ctx, "tenant onboarded", zap.String("tenant_id", created.ID), zap.String("org_type", string(created.OrgType)))
	return &Onboarded{Tenant: created, APIKey: key, Key: info}, nil
}

// CreateRecord creates the organization behind a personal record started by
// a person: type individual, its own keys, and no API key
func (s *Service) CreateRecord(ctx context.Context) (*models.Tenant, error) {
	t := &models.Tenant{Name: "Personal record", OrgType: models.OrgIndividual}
	applyDefaults(t)
	created, err := s.store.Create(ctx, t)
	if err != nil {
		return nil, err
	}
	if s.keys != nil {
		if err := s.keys.EnsureTenantKeys(ctx, created.ID); err != nil {
			if derr := s.DiscardRecord(ctx, created.ID); derr != nil {
				return nil, fmt.Errorf("create record keys: %w (and removing the record failed: %v)", err, derr)
			}
			return nil, fmt.Errorf("create record keys: %w", err)
		}
	}
	return created, nil
}

// DiscardRecord removes a personal record that failed to start: it must hold
// no documents. Its keys, if any were made, go with it.
func (s *Service) DiscardRecord(ctx context.Context, tenantID string) error {
	res, err := s.store.db.Exec(ctx, `
		DELETE FROM tenants WHERE id::text = $1 AND org_type = 'individual'
		  AND NOT EXISTS (SELECT 1 FROM source_document WHERE tenant_id::text = $1)`, tenantID)
	if err != nil {
		return fmt.Errorf("discard record: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("discard record: %w", ErrNotFound)
	}
	if s.keys != nil {
		s.keys.Forget(tenantID)
	}
	return nil
}

// Update applies a full replacement of a tenant's mutable configuration
func (s *Service) Update(ctx context.Context, t *models.Tenant) (*models.Tenant, error) {
	before, err := s.store.Get(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	// The organization type is immutable; an update may omit it
	if t.OrgType == "" {
		t.OrgType = before.OrgType
	}
	if t.OrgType != before.OrgType {
		return nil, &ValidationError{"org_type cannot change after onboarding"}
	}
	applyDefaults(t)
	if err := validate(t); err != nil {
		return nil, err
	}
	return s.store.Update(ctx, t)
}

func applyDefaults(t *models.Tenant) {
	if t.OrgType == "" {
		t.OrgType = models.OrgIndividual
	}
	if t.Status == "" {
		t.Status = models.TenantStatusActive
	}
}

// ValidationError is a client error in tenant configuration
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

func validate(t *models.Tenant) error {
	if t.Name == "" {
		return &ValidationError{"name is required"}
	}
	if !t.OrgType.Valid() {
		return &ValidationError{"org_type must be one of clinic, hospital, pharmacy, laboratory, care_home, caregiver, individual"}
	}
	switch t.Status {
	case models.TenantStatusActive, models.TenantStatusInactive, models.TenantStatusSuspended:
	default:
		return &ValidationError{"status must be active, inactive or suspended"}
	}
	if t.RateLimitPerHour < 0 || t.RateLimitPerDay < 0 {
		return &ValidationError{"rate limits cannot be negative"}
	}
	return nil
}

// Get reads a tenant
func (s *Service) Get(ctx context.Context, id string) (*models.Tenant, error) {
	return s.store.Get(ctx, id)
}

// List returns tenants
func (s *Service) List(ctx context.Context, limit, offset int) ([]*models.Tenant, error) {
	return s.store.List(ctx, limit, offset)
}

// CreateAPIKey issues a key (plaintext returned once)
func (s *Service) CreateAPIKey(ctx context.Context, tenantID, label string, scopes []string) (string, *APIKey, error) {
	t, err := s.store.Get(ctx, tenantID)
	if err != nil {
		return "", nil, err
	}
	if err := checkScopes(t.OrgType, scopes); err != nil {
		return "", nil, err
	}
	return s.store.CreateAPIKey(ctx, tenantID, label, scopes)
}

// checkScopes refuses the clinician scope outside healthcare providers: writes
// under it are recorded as clinician-entered, which a person keeping their own
// or a relative's record is not
func checkScopes(orgType models.OrgType, scopes []string) error {
	for _, sc := range scopes {
		if sc == ScopeClinician && !orgType.Professional() {
			return &ValidationError{fmt.Sprintf("the clinician scope is only for healthcare providers, not %s organizations", orgType)}
		}
	}
	return nil
}

// ListAPIKeys lists a tenant's keys without secrets
func (s *Service) ListAPIKeys(ctx context.Context, tenantID string) ([]APIKey, error) {
	return s.store.ListAPIKeys(ctx, tenantID)
}

// RevokeAPIKey revokes a key
func (s *Service) RevokeAPIKey(ctx context.Context, tenantID, keyID string) error {
	return s.store.RevokeAPIKey(ctx, tenantID, keyID)
}
