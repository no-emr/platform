package vault

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
)

// KeyWrapper wraps and unwraps tenant data keys with a key-encryption key
// (KEK). aad binds a wrapped key to its tenant: a wrapped key copied to another
// tenant's row does not unwrap. This repository ships LocalWrapper
// (local://), AWSKMSWrapper (awskms://) and GCPKMSWrapper (gcpkms://); Router
// picks one by the KEK URI's scheme. Another key service or HSM implements
// KeyWrapper with its own scheme and a case in Router.
type KeyWrapper interface {
	Wrap(ctx context.Context, kekURI string, key, aad []byte) ([]byte, error)
	Unwrap(ctx context.Context, kekURI string, wrapped, aad []byte) ([]byte, error)
	Close() error
}

// SchemeLocal is the KEK URI scheme of LocalWrapper: local://<name>, a key from VAULT_LOCAL_KEK
const SchemeLocal = "local://"

// ErrKeyUnavailable means a KEK could not be used (wrong key, revoked or
// unreachable key service). Callers fail closed.
var ErrKeyUnavailable = errors.New("vault: key unavailable")

// ---------------------------------------------------------------- local

// LocalWrapper wraps keys with AES-256-GCM under a KEK held in process memory,
// read from VAULT_LOCAL_KEK. Whoever can read that variable can unwrap every
// tenant key: keep it out of source control and images, and prefer a
// KMS-backed KeyWrapper where one is available.
type LocalWrapper struct {
	aead cipher.AEAD
}

// NewLocalWrapper creates a local wrapper from a 32-byte KEK
func NewLocalWrapper(kek []byte) (*LocalWrapper, error) {
	if len(kek) != 32 {
		return nil, fmt.Errorf("vault: local KEK must be 32 bytes, got %d", len(kek))
	}
	block, err := aes.NewCipher(kek)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &LocalWrapper{aead: aead}, nil
}

func localAAD(kekURI string, aad []byte) ([]byte, error) {
	if !strings.HasPrefix(kekURI, SchemeLocal) {
		return nil, fmt.Errorf("%w: %q is not a %s key URI", ErrKeyUnavailable, kekURI, SchemeLocal)
	}
	return append([]byte(kekURI+"|"), aad...), nil
}

// Wrap seals key under the local KEK
func (w *LocalWrapper) Wrap(_ context.Context, kekURI string, key, aad []byte) ([]byte, error) {
	full, err := localAAD(kekURI, aad)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, w.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return w.aead.Seal(nonce, nonce, key, full), nil
}

// Unwrap opens a key sealed by Wrap
func (w *LocalWrapper) Unwrap(_ context.Context, kekURI string, wrapped, aad []byte) ([]byte, error) {
	full, err := localAAD(kekURI, aad)
	if err != nil {
		return nil, err
	}
	n := w.aead.NonceSize()
	if len(wrapped) < n {
		return nil, fmt.Errorf("%w: wrapped key too short", ErrKeyUnavailable)
	}
	key, err := w.aead.Open(nil, wrapped[:n], wrapped[n:], full)
	if err != nil {
		return nil, fmt.Errorf("%w: unwrap failed", ErrKeyUnavailable)
	}
	return key, nil
}

// Close is a no-op
func (w *LocalWrapper) Close() error { return nil }
