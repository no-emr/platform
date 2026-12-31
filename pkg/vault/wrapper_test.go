package vault

import (
	"context"
	"crypto/rand"
	"errors"
	"testing"
)

func TestLocalWrapper(t *testing.T) {
	kek := make([]byte, 32)
	if _, err := rand.Read(kek); err != nil {
		t.Fatal(err)
	}
	w, err := NewLocalWrapper(kek)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	wrapped, err := w.Wrap(ctx, "local://dev", []byte("data-key"), []byte("aad"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := w.Unwrap(ctx, "local://dev", wrapped, []byte("aad")); err != nil || string(got) != "data-key" {
		t.Errorf("Unwrap() = %q, %v", got, err)
	}
	if _, err := w.Unwrap(ctx, "local://dev", wrapped, []byte("other")); !errors.Is(err, ErrKeyUnavailable) {
		t.Errorf("wrong aad error = %v", err)
	}
	if _, err := w.Wrap(ctx, "kms://projects/p/keys/k", []byte("k"), nil); !errors.Is(err, ErrKeyUnavailable) {
		t.Errorf("local wrapper accepted another scheme: %v", err)
	}
	if _, err := NewLocalWrapper([]byte("short")); err == nil {
		t.Error("short KEK accepted")
	}
}

func TestIsSealed(t *testing.T) {
	if IsSealed([]byte("plain text")) || IsSealed(nil) || IsSealed(append([]byte{'N', 'V', 1}, make([]byte, 5)...)) {
		t.Error("plaintext detected as sealed")
	}
	if !IsSealed(append([]byte{'N', 'V', 1}, make([]byte, 40)...)) {
		t.Error("sealed header not detected")
	}
}
