package tenant

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/no-emr/platform/pkg/db"
	"github.com/no-emr/platform/pkg/models"
)

// ErrNotFound is returned when a tenant or key does not exist
var ErrNotFound = errors.New("tenant: not found")

// Principal is an authenticated API key
type Principal struct {
	TenantID string
	KeyID    string
	Scopes   []string
}

// APIKey describes a key without its secret
type APIKey struct {
	ID         string     `json:"id"`
	Prefix     string     `json:"prefix"`
	Label      string     `json:"label"`
	Scopes     []string   `json:"scopes"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

// Store reads and writes tenants and API keys. Tenants and keys are platform
// tables without RLS; callers are platform-operator or authentication code.
type Store struct {
	db db.DB
}

// NewStore creates a tenant store
func NewStore(database db.DB) *Store {
	return &Store{db: database}
}

const tenantColumns = `id::text, name, status, COALESCE(rate_limit_per_hour, 0), COALESCE(rate_limit_per_day, 0),
	COALESCE(settings, '{}'::jsonb), COALESCE(metadata, '{}'::jsonb), created_at, updated_at, COALESCE(kms_key_name, ''), org_type`

func scanTenant(row interface{ Scan(...interface{}) error }) (*models.Tenant, error) {
	var t models.Tenant
	var status, orgType string
	var settings, metadata []byte
	if err := row.Scan(&t.ID, &t.Name, &status, &t.RateLimitPerHour, &t.RateLimitPerDay,
		&settings, &metadata, &t.CreatedAt, &t.UpdatedAt, &t.KMSKeyName, &orgType); err != nil {
		return nil, err
	}
	t.Status, t.OrgType = models.TenantStatus(status), models.OrgType(orgType)
	if err := json.Unmarshal(settings, &t.Settings); err != nil {
		return nil, fmt.Errorf("decode settings: %w", err)
	}
	if err := json.Unmarshal(metadata, &t.Metadata); err != nil {
		return nil, fmt.Errorf("decode metadata: %w", err)
	}
	return &t, nil
}

// Create inserts a tenant and returns it with its generated ID
func (s *Store) Create(ctx context.Context, t *models.Tenant) (*models.Tenant, error) {
	settings, metadata, err := encodeJSON(t)
	if err != nil {
		return nil, err
	}
	created, err := scanTenant(s.db.QueryRow(ctx, `
		INSERT INTO tenants (name, status, rate_limit_per_hour, rate_limit_per_day, settings, metadata, kms_key_name, org_type)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8)
		RETURNING `+tenantColumns,
		t.Name, string(t.Status), t.RateLimitPerHour, t.RateLimitPerDay, settings, metadata, t.KMSKeyName, string(t.OrgType)))
	if err != nil {
		return nil, fmt.Errorf("create tenant: %w", err)
	}
	return created, nil
}

// Update replaces a tenant's mutable fields
func (s *Store) Update(ctx context.Context, t *models.Tenant) (*models.Tenant, error) {
	settings, metadata, err := encodeJSON(t)
	if err != nil {
		return nil, err
	}
	updated, err := scanTenant(s.db.QueryRow(ctx, `
		UPDATE tenants SET name = $2, status = $3, rate_limit_per_hour = $4, rate_limit_per_day = $5, settings = $6, metadata = $7
		WHERE id::text = $1
		RETURNING `+tenantColumns,
		t.ID, t.Name, string(t.Status), t.RateLimitPerHour, t.RateLimitPerDay, settings, metadata))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("update tenant: %w", err)
	}
	return updated, nil
}

// Get reads a tenant
func (s *Store) Get(ctx context.Context, id string) (*models.Tenant, error) {
	t, err := scanTenant(s.db.QueryRow(ctx, `SELECT `+tenantColumns+` FROM tenants WHERE id::text = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get tenant: %w", err)
	}
	return t, nil
}

// List returns tenants ordered by creation time
func (s *Store) List(ctx context.Context, limit, offset int) ([]*models.Tenant, error) {
	rows, err := s.db.Query(ctx, `SELECT `+tenantColumns+` FROM tenants ORDER BY created_at LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list tenants: %w", err)
	}
	defer rows.Close()
	var out []*models.Tenant
	for rows.Next() {
		t, err := scanTenant(rows)
		if err != nil {
			return nil, fmt.Errorf("scan tenant: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// legacyArtifacts lists sources whose document is stored outside the tenant's
// prefix (written before encryption and not yet backfilled)
func (s *Store) legacyArtifacts(ctx context.Context, tenantID string) ([]string, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id::text FROM source_document
		WHERE tenant_id::text = $1 AND storage_uri NOT LIKE 'inline:%' AND storage_uri NOT LIKE '%tenants/' || tenant_id::text || '/%'`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list legacy artifacts: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan legacy artifact: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// delete removes a tenant that is not active; every tenant table cascades
func (s *Store) delete(ctx context.Context, tenantID string) error {
	res, err := s.db.Exec(ctx, `DELETE FROM tenants WHERE id::text = $1 AND status <> 'active'`, tenantID)
	if err != nil {
		return fmt.Errorf("delete tenant: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrActive // reactivated since it was checked
	}
	return nil
}

func encodeJSON(t *models.Tenant) (string, string, error) {
	settings, err := json.Marshal(nonNilMap(t.Settings))
	if err != nil {
		return "", "", err
	}
	metadata, err := json.Marshal(nonNilMap(t.Metadata))
	if err != nil {
		return "", "", err
	}
	return string(settings), string(metadata), nil
}

// CreateAPIKey issues a key and returns it in plaintext exactly once
func (s *Store) CreateAPIKey(ctx context.Context, tenantID, label string, scopes []string) (string, *APIKey, error) {
	scopes, err := NormalizeScopes(scopes)
	if err != nil {
		return "", nil, err
	}
	key, err := GenerateKey()
	if err != nil {
		return "", nil, err
	}
	info := &APIKey{Prefix: key[:len(keyPrefix)+6], Label: label, Scopes: scopes}
	err = s.db.QueryRow(ctx, `
		INSERT INTO api_key (tenant_id, key_hash, key_prefix, label, scopes)
		VALUES ($1, $2, $3, $4, $5) RETURNING id::text, created_at`,
		tenantID, HashKey(key), info.Prefix, label, scopes).Scan(&info.ID, &info.CreatedAt)
	if err != nil {
		return "", nil, fmt.Errorf("create api key: %w", err)
	}
	return key, info, nil
}

// ListAPIKeys returns a tenant's keys without secrets
func (s *Store) ListAPIKeys(ctx context.Context, tenantID string) ([]APIKey, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id::text, key_prefix, label, scopes, created_at, last_used_at, revoked_at
		FROM api_key WHERE tenant_id::text = $1 ORDER BY created_at`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list api keys: %w", err)
	}
	defer rows.Close()
	keys := []APIKey{}
	for rows.Next() {
		var k APIKey
		if err := rows.Scan(&k.ID, &k.Prefix, &k.Label, typeMap.SQLScanner(&k.Scopes), &k.CreatedAt, &k.LastUsedAt, &k.RevokedAt); err != nil {
			return nil, fmt.Errorf("scan api key: %w", err)
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

// RevokeAPIKey revokes a key; revoked keys stop authenticating immediately
func (s *Store) RevokeAPIKey(ctx context.Context, tenantID, keyID string) error {
	res, err := s.db.Exec(ctx, `UPDATE api_key SET revoked_at = NOW() WHERE tenant_id::text = $1 AND id::text = $2 AND revoked_at IS NULL`,
		tenantID, keyID)
	if err != nil {
		return fmt.Errorf("revoke api key: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Authenticate resolves a plaintext key to its tenant and scopes. Keys of
// inactive tenants and revoked keys do not authenticate.
func (s *Store) Authenticate(ctx context.Context, key string) (*Principal, error) {
	var p Principal
	err := s.db.QueryRow(ctx, `
		UPDATE api_key k SET last_used_at = NOW()
		FROM tenants t
		WHERE k.key_hash = $1 AND k.revoked_at IS NULL AND t.id = k.tenant_id AND t.status = 'active'
		RETURNING k.tenant_id::text, k.id::text, k.scopes`, HashKey(key),
	).Scan(&p.TenantID, &p.KeyID, typeMap.SQLScanner(&p.Scopes))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("authenticate api key: %w", err)
	}
	return &p, nil
}

var typeMap = pgtype.NewMap()

func nonNilMap(m map[string]interface{}) map[string]interface{} {
	if m == nil {
		return map[string]interface{}{}
	}
	return m
}
