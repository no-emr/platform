package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	gcs "cloud.google.com/go/storage"
	"google.golang.org/api/iterator"
)

// GCSOptions configure a GCSStore
type GCSOptions struct {
	Bucket string
	// Prefix is prepended to every key
	Prefix string
}

// GCSStore stores objects in a Google Cloud Storage bucket. Credentials are
// Application Default Credentials: GOOGLE_APPLICATION_CREDENTIALS, or the
// service account of the pod or VM (GKE Workload Identity). The emulator
// address in STORAGE_EMULATOR_HOST is honored, for tests.
type GCSStore struct {
	client *gcs.Client
	bucket *gcs.BucketHandle
	o      GCSOptions
}

// NewGCSStore creates a GCSStore
func NewGCSStore(ctx context.Context, o GCSOptions) (*GCSStore, error) {
	if o.Bucket == "" {
		return nil, errors.New("storage: STORAGE_BUCKET is required for the gcs backend")
	}
	client, err := gcs.NewClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("storage: create GCS client: %w", err)
	}
	return &GCSStore{client: client, bucket: client.Bucket(o.Bucket), o: o}, nil
}

func (s *GCSStore) key(key string) string {
	if s.o.Prefix == "" {
		return key
	}
	return strings.TrimSuffix(s.o.Prefix, "/") + "/" + key
}

// Put writes data under key
func (s *GCSStore) Put(ctx context.Context, key string, data []byte, contentType string) (string, error) {
	if err := ValidateKey(key); err != nil {
		return "", err
	}
	w := s.bucket.Object(s.key(key)).NewWriter(ctx)
	w.ContentType = contentType
	if _, err := w.Write(data); err != nil {
		_ = w.Close()
		return "", fmt.Errorf("storage: put %s: %w", key, err)
	}
	if err := w.Close(); err != nil {
		return "", fmt.Errorf("storage: put %s: %w", key, err)
	}
	return "gs://" + s.o.Bucket + "/" + s.key(key), nil
}

// Get reads the object under key
func (s *GCSStore) Get(ctx context.Context, key string) ([]byte, error) {
	if err := ValidateKey(key); err != nil {
		return nil, err
	}
	r, err := s.bucket.Object(s.key(key)).NewReader(ctx)
	if errors.Is(err, gcs.ErrObjectNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("storage: get %s: %w", key, err)
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("storage: read %s: %w", key, err)
	}
	return data, nil
}

// Delete removes the object under key
func (s *GCSStore) Delete(ctx context.Context, key string) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	err := s.bucket.Object(s.key(key)).Delete(ctx)
	if err != nil && !errors.Is(err, gcs.ErrObjectNotExist) {
		return fmt.Errorf("storage: delete %s: %w", key, err)
	}
	return nil
}

// DeleteAll removes every object under prefix + "/"
func (s *GCSStore) DeleteAll(ctx context.Context, prefix string) error {
	if err := ValidateKey(prefix); err != nil {
		return err
	}
	it := s.bucket.Objects(ctx, &gcs.Query{Prefix: s.key(prefix) + "/"})
	for {
		attrs, err := it.Next()
		if errors.Is(err, iterator.Done) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("storage: list %s: %w", prefix, err)
		}
		if err := s.bucket.Object(attrs.Name).Delete(ctx); err != nil && !errors.Is(err, gcs.ErrObjectNotExist) {
			return fmt.Errorf("storage: delete all under %s: %w", prefix, err)
		}
	}
}

// Close releases the client
func (s *GCSStore) Close() error { return s.client.Close() }
