package vault

import (
	"context"
	"errors"
	"fmt"

	"github.com/no-emr/platform/pkg/storage"
)

// ArtifactStore stores source artifacts (photos, PDFs, audio, payloads)
// encrypted with the tenant's data key, under a per-tenant key prefix
// (tenants/<tenant_id>/<source_id>). Object storage only ever holds ciphertext.
type ArtifactStore struct {
	store  storage.Store
	sealer Sealer
}

// NewArtifactStore wraps an object store
func NewArtifactStore(store storage.Store, sealer Sealer) *ArtifactStore {
	return &ArtifactStore{store: store, sealer: sealer}
}

// ArtifactKey is the object key of a tenant's source artifact
func ArtifactKey(tenantID, sourceID string) string {
	return "tenants/" + tenantID + "/" + sourceID
}

// Put encrypts data and stores it; the returned URI identifies the object
func (a *ArtifactStore) Put(ctx context.Context, tenantID, sourceID string, data []byte, contentType string) (string, error) {
	if tenantID == "" || sourceID == "" {
		return "", fmt.Errorf("vault: artifact needs tenant and source IDs")
	}
	sealed, err := a.sealer.Seal(ctx, tenantID, PurposeArtifact, sourceID, data)
	if err != nil {
		return "", fmt.Errorf("encrypt artifact: %w", err)
	}
	// The real content type is in source_document; the object is opaque ciphertext
	_ = contentType
	return a.store.Put(ctx, ArtifactKey(tenantID, sourceID), sealed, "application/octet-stream")
}

// Get loads and decrypts an artifact. Objects written before encryption (key =
// source ID, plaintext) are still readable until the backfill re-encrypts them.
func (a *ArtifactStore) Get(ctx context.Context, tenantID, sourceID string) ([]byte, error) {
	data, err := a.store.Get(ctx, ArtifactKey(tenantID, sourceID))
	if errors.Is(err, storage.ErrNotFound) {
		legacy, lerr := a.store.Get(ctx, sourceID)
		if lerr != nil {
			return nil, err
		}
		if IsSealed(legacy) {
			return nil, fmt.Errorf("vault: unexpected sealed object at legacy key")
		}
		return legacy, nil
	}
	if err != nil {
		return nil, err
	}
	return a.sealer.Open(ctx, tenantID, PurposeArtifact, sourceID, data)
}

// Delete removes one artifact, and its copy under the legacy key if one is
// left; a missing object is not an error
func (a *ArtifactStore) Delete(ctx context.Context, tenantID, sourceID string) error {
	if tenantID == "" || sourceID == "" {
		return fmt.Errorf("vault: artifact needs tenant and source IDs")
	}
	if err := a.store.Delete(ctx, ArtifactKey(tenantID, sourceID)); err != nil {
		return fmt.Errorf("delete artifact: %w", err)
	}
	if err := a.store.Delete(ctx, sourceID); err != nil {
		return fmt.Errorf("delete legacy artifact: %w", err)
	}
	return nil
}

// DeleteTenant removes every artifact of a tenant. legacyIDs are sources whose
// object is still stored under its bare source ID (written before encryption).
func (a *ArtifactStore) DeleteTenant(ctx context.Context, tenantID string, legacyIDs []string) error {
	if tenantID == "" {
		return fmt.Errorf("vault: tenant ID is required")
	}
	for _, id := range legacyIDs {
		if err := a.store.Delete(ctx, id); err != nil {
			return fmt.Errorf("delete legacy artifact: %w", err)
		}
	}
	if err := a.store.DeleteAll(ctx, "tenants/"+tenantID); err != nil {
		return fmt.Errorf("delete tenant artifacts: %w", err)
	}
	return nil
}

// Close closes the underlying store
func (a *ArtifactStore) Close() error {
	return a.store.Close()
}
