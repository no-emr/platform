// Package vault encrypts tenant data with per-tenant keys wrapped by a
// key-encryption key (KEK) through a KeyWrapper.
//
// Key hierarchy (docs/security/ENCRYPTION.md):
//
//	KEK (KeyWrapper: the local wrapper here; a KMS-backed wrapper in a
//	     deployment that adds one; platform key or a per-tenant key)
//	 └─ per-tenant data keys (AES-256, versioned, rotatable)   tenant_key purpose=data
//	 └─ per-tenant index key (HMAC-SHA256, never rotated)     tenant_key purpose=index
//
// Data keys encrypt values with AES-256-GCM. Every ciphertext is bound to its
// tenant, purpose and record by additional authenticated data, so ciphertext
// moved between rows or tenants fails to decrypt. The index key produces
// blind indexes (keyed hashes) used to look values up without storing them.
//
// Revoking or destroying a tenant's KEK makes its vault unreadable once cached
// keys expire (crypto-shredding); every operation then fails closed.
package vault

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/no-emr/platform/pkg/db"
)

// Purposes bind ciphertext to the kind of data it holds
const (
	PurposeIdentifier = "patient_identifier"
	PurposeArtifact   = "artifact"
	PurposeExtraction = "extraction"
	// PurposeWebhookSecret and PurposeEvent: webhook signing secrets and event
	// payloads waiting to be delivered
	PurposeWebhookSecret = "webhook_secret"
	PurposeEvent         = "event"
	// PurposeFact seals a fact's raw_name and data, and a link's rationale; PurposeFactGroup is the
	// blind index of the name the current-state views group by
	PurposeFact      = "patient_fact"
	PurposeFactGroup = "fact_group"
)

const (
	keyData  = "data"
	keyIndex = "index"
)

// magic prefixes every vault ciphertext: "NV", format version 1
var magic = []byte{'N', 'V', 1}

const headerLen = 3 + 4 + 12 // magic, key version, nonce

// ErrNoTenant is returned when the tenant does not exist
var ErrNoTenant = errors.New("vault: tenant not found")

// Sealer is the encryption surface services depend on
type Sealer interface {
	Seal(ctx context.Context, tenantID, purpose, recordID string, plaintext []byte) ([]byte, error)
	Open(ctx context.Context, tenantID, purpose, recordID string, ciphertext []byte) ([]byte, error)
	BlindIndex(ctx context.Context, tenantID, purpose, value string) (string, error)
}

type cachedKey struct {
	key     []byte
	expires time.Time
}

type cachedVersion struct {
	version int
	expires time.Time
}

// Vault implements Sealer over the tenant_key table and a KeyWrapper
type Vault struct {
	db         db.DB
	wrapper    KeyWrapper
	defaultKEK string
	ttl        time.Duration
	now        func() time.Time

	mu      sync.Mutex
	keys    map[string]cachedKey     // tenant|purpose|version -> key
	current map[string]cachedVersion // tenant|purpose -> current version
}

// New creates a vault. defaultKEK is used for tenants without their own key.
// ttl bounds how long unwrapped keys stay in memory (and so how long a KEK
// revocation takes to take effect).
func New(database db.DB, wrapper KeyWrapper, defaultKEK string, ttl time.Duration) (*Vault, error) {
	if defaultKEK == "" {
		return nil, fmt.Errorf("vault: a default KEK is required")
	}
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return &Vault{db: database, wrapper: wrapper, defaultKEK: defaultKEK, ttl: ttl, now: time.Now,
		keys: map[string]cachedKey{}, current: map[string]cachedVersion{}}, nil
}

// Close releases the key wrapper and forgets cached keys
func (v *Vault) Close() error {
	v.Forget("")
	return v.wrapper.Close()
}

// Forget drops cached keys for a tenant ("" for all)
func (v *Vault) Forget(tenantID string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for k, c := range v.keys {
		if tenantID == "" || bytes.HasPrefix([]byte(k), []byte(tenantID+"|")) {
			clear(c.key)
			delete(v.keys, k)
		}
	}
	for k := range v.current {
		if tenantID == "" || bytes.HasPrefix([]byte(k), []byte(tenantID+"|")) {
			delete(v.current, k)
		}
	}
}

func tenantAAD(tenantID, purpose string) []byte {
	return []byte("noemr/tenant-key|" + tenantID + "|" + purpose)
}

func recordAAD(tenantID, purpose, recordID string, version int) []byte {
	return []byte(fmt.Sprintf("noemr/v1|%s|%s|%s|%d", tenantID, purpose, recordID, version))
}

// kekFor returns the tenant's KEK URI, or the platform default
func (v *Vault) kekFor(ctx context.Context, tenantID string) (string, error) {
	var kek sql.NullString
	err := v.db.QueryRow(ctx, `SELECT kms_key_name FROM tenants WHERE id::text = $1`, tenantID).Scan(&kek)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoTenant
	}
	if err != nil {
		return "", fmt.Errorf("vault: read tenant KEK: %w", err)
	}
	if kek.Valid && kek.String != "" {
		return kek.String, nil
	}
	return v.defaultKEK, nil
}

// CheckKEK verifies the service can use a KEK (wrap and unwrap a probe), so a
// customer key without the right IAM grant is rejected before any data uses it
func (v *Vault) CheckKEK(ctx context.Context, kekURI string) error {
	probe := make([]byte, 32)
	if _, err := rand.Read(probe); err != nil {
		return err
	}
	aad := []byte("noemr/kek-check")
	wrapped, err := v.wrapper.Wrap(ctx, kekURI, probe, aad)
	if err != nil {
		return err
	}
	got, err := v.wrapper.Unwrap(ctx, kekURI, wrapped, aad)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, probe) {
		return fmt.Errorf("%w: KEK round trip mismatch", ErrKeyUnavailable)
	}
	return nil
}

// EnsureTenantKeys creates the tenant's data and index keys if they do not exist,
// wrapped with the tenant's KEK. It is safe to call concurrently and repeatedly.
func (v *Vault) EnsureTenantKeys(ctx context.Context, tenantID string) error {
	kek, err := v.kekFor(ctx, tenantID)
	if err != nil {
		return err
	}
	for _, purpose := range []string{keyData, keyIndex} {
		var exists bool
		if err := v.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tenant_key WHERE tenant_id::text = $1 AND purpose = $2)`,
			tenantID, purpose).Scan(&exists); err != nil {
			return fmt.Errorf("vault: check tenant key: %w", err)
		}
		if exists {
			continue
		}
		if err := v.insertKey(ctx, tenantID, purpose, 1, kek); err != nil {
			return err
		}
	}
	return nil
}

func (v *Vault) insertKey(ctx context.Context, tenantID, purpose string, version int, kek string) error {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return fmt.Errorf("vault: generate key: %w", err)
	}
	wrapped, err := v.wrapper.Wrap(ctx, kek, key, tenantAAD(tenantID, purpose))
	clear(key)
	if err != nil {
		return err
	}
	_, err = v.db.Exec(ctx, `
		INSERT INTO tenant_key (tenant_id, purpose, version, kek_uri, wrapped_key)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (tenant_id, purpose, version) DO NOTHING`, tenantID, purpose, version, kek, wrapped)
	if err != nil {
		return fmt.Errorf("vault: store tenant key: %w", err)
	}
	return nil
}

// RotateDataKey creates a new data key version; new ciphertext uses it, old
// ciphertext stays readable with the earlier versions. Returns the new version.
func (v *Vault) RotateDataKey(ctx context.Context, tenantID string) (int, error) {
	if err := v.EnsureTenantKeys(ctx, tenantID); err != nil {
		return 0, err
	}
	kek, err := v.kekFor(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	var latest int
	if err := v.db.QueryRow(ctx, `SELECT COALESCE(MAX(version), 0) FROM tenant_key WHERE tenant_id::text = $1 AND purpose = $2`,
		tenantID, keyData).Scan(&latest); err != nil {
		return 0, fmt.Errorf("vault: read key version: %w", err)
	}
	if err := v.insertKey(ctx, tenantID, keyData, latest+1, kek); err != nil {
		return 0, err
	}
	if _, err := v.db.Exec(ctx, `UPDATE tenant_key SET retired_at = NOW() WHERE tenant_id::text = $1 AND purpose = $2 AND version < $3 AND retired_at IS NULL`,
		tenantID, keyData, latest+1); err != nil {
		return 0, fmt.Errorf("vault: retire old key: %w", err)
	}
	v.Forget(tenantID)
	return latest + 1, nil
}

// SetTenantKEK moves the tenant to a new KEK (e.g. a key the organization controls): every tenant key is unwrapped with the old KEK and re-wrapped with the
// new one. Data ciphertext is unchanged. An empty kekURI returns to the platform key.
func (v *Vault) SetTenantKEK(ctx context.Context, tenantID, kekURI string) error {
	if err := v.EnsureTenantKeys(ctx, tenantID); err != nil {
		return err
	}
	target := kekURI
	if target == "" {
		target = v.defaultKEK
	}
	tx, err := v.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("vault: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.Query(ctx, `SELECT purpose, version, kek_uri, wrapped_key FROM tenant_key WHERE tenant_id::text = $1 FOR UPDATE`, tenantID)
	if err != nil {
		return fmt.Errorf("vault: read tenant keys: %w", err)
	}
	type row struct {
		purpose, kek string
		version      int
		wrapped      []byte
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.purpose, &r.version, &r.kek, &r.wrapped); err != nil {
			rows.Close()
			return fmt.Errorf("vault: scan tenant key: %w", err)
		}
		all = append(all, r)
	}
	rows.Close()
	for _, r := range all {
		if r.kek == target {
			continue
		}
		aad := tenantAAD(tenantID, r.purpose)
		key, err := v.wrapper.Unwrap(ctx, r.kek, r.wrapped, aad)
		if err != nil {
			return err
		}
		rewrapped, err := v.wrapper.Wrap(ctx, target, key, aad)
		clear(key)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tenant_key SET kek_uri = $4, wrapped_key = $5 WHERE tenant_id::text = $1 AND purpose = $2 AND version = $3`,
			tenantID, r.purpose, r.version, target, rewrapped); err != nil {
			return fmt.Errorf("vault: store re-wrapped key: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE tenants SET kms_key_name = NULLIF($2, '') WHERE id::text = $1`, tenantID, kekURI); err != nil {
		return fmt.Errorf("vault: set tenant KEK: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("vault: commit: %w", err)
	}
	v.Forget(tenantID)
	return nil
}

// key returns the unwrapped key for (tenant, purpose, version); version 0 means current
func (v *Vault) key(ctx context.Context, tenantID, purpose string, version int) ([]byte, int, error) {
	now := v.now()
	if version == 0 {
		v.mu.Lock()
		c, ok := v.current[tenantID+"|"+purpose]
		v.mu.Unlock()
		if ok && now.Before(c.expires) {
			version = c.version
		}
	}
	if version != 0 {
		v.mu.Lock()
		c, ok := v.keys[fmt.Sprintf("%s|%s|%d", tenantID, purpose, version)]
		// Copied under the lock: Forget zeroes the cached bytes, and a caller
		// still encrypting with them would seal data under an all-zero key
		key := bytes.Clone(c.key)
		v.mu.Unlock()
		if ok && now.Before(c.expires) {
			return key, version, nil
		}
	}

	current := version == 0
	var kek string
	var wrapped []byte
	read := func() error {
		if current {
			return v.db.QueryRow(ctx, `SELECT version, kek_uri, wrapped_key FROM tenant_key
				WHERE tenant_id::text = $1 AND purpose = $2 AND retired_at IS NULL ORDER BY version DESC LIMIT 1`,
				tenantID, purpose).Scan(&version, &kek, &wrapped)
		}
		return v.db.QueryRow(ctx, `SELECT version, kek_uri, wrapped_key FROM tenant_key
			WHERE tenant_id::text = $1 AND purpose = $2 AND version = $3`, tenantID, purpose, version).Scan(&version, &kek, &wrapped)
	}
	err := read()
	if errors.Is(err, sql.ErrNoRows) && current {
		// First use for this tenant: create its keys lazily. Only lookups of the
		// current key do this; a missing specific version (decrypting old data)
		// stays missing, so deleted keys are never silently replaced.
		if err := v.EnsureTenantKeys(ctx, tenantID); err != nil {
			return nil, 0, err
		}
		err = read()
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, fmt.Errorf("%w: tenant key version %d not found", ErrKeyUnavailable, version)
	}
	if err != nil {
		return nil, 0, fmt.Errorf("vault: read tenant key: %w", err)
	}
	key, err := v.wrapper.Unwrap(ctx, kek, wrapped, tenantAAD(tenantID, purpose))
	if err != nil {
		return nil, 0, err
	}
	expires := now.Add(v.ttl)
	v.mu.Lock()
	v.keys[fmt.Sprintf("%s|%s|%d", tenantID, purpose, version)] = cachedKey{key: bytes.Clone(key), expires: expires}
	if current {
		v.current[tenantID+"|"+purpose] = cachedVersion{version: version, expires: expires}
	}
	v.mu.Unlock()
	return key, version, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Seal encrypts plaintext with the tenant's current data key
func (v *Vault) Seal(ctx context.Context, tenantID, purpose, recordID string, plaintext []byte) ([]byte, error) {
	key, version, err := v.key(ctx, tenantID, keyData, 0)
	if err != nil {
		return nil, err
	}
	aead, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, headerLen, headerLen+len(plaintext)+aead.Overhead())
	copy(out, magic)
	binary.BigEndian.PutUint32(out[3:7], uint32(version))
	if _, err := rand.Read(out[7:headerLen]); err != nil {
		return nil, err
	}
	return aead.Seal(out, out[7:headerLen], plaintext, recordAAD(tenantID, purpose, recordID, version)), nil
}

// Open decrypts a Seal output
func (v *Vault) Open(ctx context.Context, tenantID, purpose, recordID string, ciphertext []byte) ([]byte, error) {
	if !IsSealed(ciphertext) {
		return nil, fmt.Errorf("vault: not a vault ciphertext")
	}
	version := int(binary.BigEndian.Uint32(ciphertext[3:7]))
	key, _, err := v.key(ctx, tenantID, keyData, version)
	if err != nil {
		return nil, err
	}
	aead, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	plaintext, err := aead.Open(nil, ciphertext[7:headerLen], ciphertext[headerLen:], recordAAD(tenantID, purpose, recordID, version))
	if err != nil {
		return nil, fmt.Errorf("vault: decryption failed (wrong tenant, purpose or record, or tampered data)")
	}
	return plaintext, nil
}

// IsSealed reports whether b looks like a vault ciphertext
func IsSealed(b []byte) bool {
	return len(b) > headerLen && bytes.Equal(b[:3], magic)
}

// BlindIndex returns a keyed hash of value for lookups: equal values give equal
// indexes within a tenant and purpose; the value cannot be recovered from it,
// and the same value has unrelated indexes in different tenants.
func (v *Vault) BlindIndex(ctx context.Context, tenantID, purpose, value string) (string, error) {
	key, _, err := v.key(ctx, tenantID, keyIndex, 0) // the index key has a single version
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(purpose + "|" + value))
	return hex.EncodeToString(mac.Sum(nil)), nil
}
