// Package storage persists raw source bytes (images, PDFs, audio) received by
// channel apps so that platform services can load them by source ID without
// talking to the channel provider.
package storage

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/no-emr/platform/pkg/config"
)

// ErrNotFound is returned when no object exists for a key
var ErrNotFound = errors.New("storage: object not found")

// Store reads and writes immutable objects by key
type Store interface {
	// Put writes data under key and returns a URI describing the location
	Put(ctx context.Context, key string, data []byte, contentType string) (string, error)

	// Get returns the bytes stored under key, or ErrNotFound
	Get(ctx context.Context, key string) ([]byte, error)

	// Delete removes the object under key; a missing object is not an error
	Delete(ctx context.Context, key string) error

	// DeleteAll removes every object under prefix + "/"; none is not an error
	DeleteAll(ctx context.Context, prefix string) error

	// Close releases resources
	Close() error
}

var validKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(/[A-Za-z0-9][A-Za-z0-9._-]*)*$`)

// ValidateKey rejects keys that could escape the store root or are empty
func ValidateKey(key string) error {
	if len(key) == 0 || len(key) > 512 || !validKey.MatchString(key) {
		return fmt.Errorf("storage: invalid key %q", key)
	}
	return nil
}

// New creates the Store selected by configuration
func New(ctx context.Context, cfg config.StorageConfig) (Store, error) {
	switch cfg.Backend {
	case "file", "":
		return NewFileStore(cfg.Dir)
	case "s3":
		return NewS3Store(ctx, S3Options{Bucket: cfg.Bucket, Prefix: cfg.Prefix, Region: cfg.S3Region, Endpoint: cfg.S3Endpoint,
			PathStyle: cfg.S3PathStyle, SSE: cfg.S3SSE, SSEKMSKeyID: cfg.S3SSEKMSKeyID})
	case "gcs":
		return NewGCSStore(ctx, GCSOptions{Bucket: cfg.Bucket, Prefix: cfg.Prefix})
	default:
		return nil, fmt.Errorf("unsupported storage backend: %s (supported: file, s3, gcs)", cfg.Backend)
	}
}
