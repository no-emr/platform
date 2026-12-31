package storage

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestFileStore_PutGet(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewFileStore() error = %v", err)
	}
	ctx := context.Background()

	uri, err := store.Put(ctx, "sources/abc-123", []byte("image-bytes"), "image/png")
	if err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	if !strings.HasPrefix(uri, "file://") {
		t.Errorf("Put() uri = %q, want file:// prefix", uri)
	}

	got, err := store.Get(ctx, "sources/abc-123")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if string(got) != "image-bytes" {
		t.Errorf("Get() = %q, want %q", got, "image-bytes")
	}
}

func TestFileStore_DeleteAll(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, key := range []string{"tenants/a/1", "tenants/a/2", "tenants/ab/1"} {
		if _, err := store.Put(ctx, key, []byte("x"), ""); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ { // the second call finds nothing
		if err := store.DeleteAll(ctx, "tenants/a"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.Get(ctx, "tenants/a/1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("object under the prefix survived: %v", err)
	}
	if _, err := store.Get(ctx, "tenants/ab/1"); err != nil {
		t.Errorf("object of another prefix was deleted: %v", err)
	}
	for _, bad := range []string{"", "..", "tenants/../x", "/"} {
		if err := store.DeleteAll(ctx, bad); err == nil {
			t.Errorf("DeleteAll(%q) accepted", bad)
		}
	}
}

func TestFileStore_GetMissing(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewFileStore() error = %v", err)
	}
	if _, err := store.Get(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get() error = %v, want ErrNotFound", err)
	}
}

func TestValidateKey(t *testing.T) {
	tests := []struct {
		key     string
		wantErr bool
	}{
		{"abc-123", false},
		{"sources/abc_123.bin", false},
		{"", true},
		{"../etc/passwd", true},
		{"a/../b", true},
		{"/abs", true},
		{"a//b", true},
		{"a b", true},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			if err := ValidateKey(tt.key); (err != nil) != tt.wantErr {
				t.Errorf("ValidateKey(%q) error = %v, wantErr %v", tt.key, err, tt.wantErr)
			}
		})
	}
}
