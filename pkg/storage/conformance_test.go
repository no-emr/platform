package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// conform checks what every Store must do. Each backend runs it: the file
// store always, S3 and GCS when their test endpoints are set (make
// test-cloud starts MinIO and fake-gcs-server).
func conform(t *testing.T, s Store, uriPrefix string) {
	t.Helper()
	ctx := context.Background()
	run := fmt.Sprintf("conformance-%d", time.Now().UnixNano())
	k := func(rest string) string { return run + "/" + rest }

	uri, err := s.Put(ctx, k("a/1"), []byte("one"), "image/png")
	if err != nil || !strings.HasPrefix(uri, uriPrefix) {
		t.Fatalf("Put = %q, %v", uri, err)
	}
	if got, err := s.Get(ctx, k("a/1")); err != nil || string(got) != "one" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	// Overwrite, and empty objects
	if _, err := s.Put(ctx, k("a/1"), []byte("uno"), ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(ctx, k("a/1")); string(got) != "uno" {
		t.Errorf("after overwrite = %q", got)
	}
	if _, err := s.Put(ctx, k("empty"), nil, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(ctx, k("empty")); err != nil || len(got) != 0 {
		t.Errorf("empty = %q, %v", got, err)
	}
	if _, err := s.Get(ctx, k("missing")); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing = %v, want ErrNotFound", err)
	}
	if err := s.Delete(ctx, k("missing")); err != nil {
		t.Errorf("delete missing = %v", err)
	}
	if err := s.Delete(ctx, k("empty")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, k("empty")); !errors.Is(err, ErrNotFound) {
		t.Errorf("after delete = %v", err)
	}
	// DeleteAll takes the prefix and everything under it, and nothing beside it
	for _, key := range []string{"a/2", "a/deep/3", "ab/1"} {
		if _, err := s.Put(ctx, k(key), []byte("x"), ""); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := s.DeleteAll(ctx, k("a")); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"a/1", "a/2", "a/deep/3"} {
		if _, err := s.Get(ctx, k(key)); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s survived DeleteAll: %v", key, err)
		}
	}
	if _, err := s.Get(ctx, k("ab/1")); err != nil {
		t.Errorf("a neighbouring prefix was deleted: %v", err)
	}
	for _, bad := range []string{"", "..", "a/../b", "/x", "a//b"} {
		if _, err := s.Put(ctx, bad, nil, ""); err == nil {
			t.Errorf("Put(%q) accepted", bad)
		}
	}
	_ = s.DeleteAll(ctx, run)
}

func TestFileStoreConforms(t *testing.T) {
	s, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	conform(t, s, "file://")
}

// TestS3StoreConforms runs against NOEMR_TEST_S3_ENDPOINT (MinIO) with the
// bucket NOEMR_TEST_S3_BUCKET and AWS_ACCESS_KEY_ID / AWS_SECRET_ACCESS_KEY
func TestS3StoreConforms(t *testing.T) {
	endpoint := os.Getenv("NOEMR_TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("NOEMR_TEST_S3_ENDPOINT not set")
	}
	s, err := NewS3Store(context.Background(), S3Options{Bucket: os.Getenv("NOEMR_TEST_S3_BUCKET"), Prefix: "noemr-test",
		Region: "us-east-1", Endpoint: endpoint, PathStyle: true})
	if err != nil {
		t.Fatal(err)
	}
	conform(t, s, "s3://")
}

// TestGCSStoreConforms runs against STORAGE_EMULATOR_HOST (fake-gcs-server)
// with the bucket NOEMR_TEST_GCS_BUCKET
func TestGCSStoreConforms(t *testing.T) {
	if os.Getenv("STORAGE_EMULATOR_HOST") == "" {
		t.Skip("STORAGE_EMULATOR_HOST not set")
	}
	s, err := NewGCSStore(context.Background(), GCSOptions{Bucket: os.Getenv("NOEMR_TEST_GCS_BUCKET"), Prefix: "noemr-test"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	conform(t, s, "gs://")
}
