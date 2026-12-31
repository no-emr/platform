package export

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

// A passphrase-protected archive is the zip, encrypted:
//
//	magic "NOEMRX01" | salt (16) | iterations (uint32, big-endian) | nonce (12) | AES-256-GCM ciphertext
//
// The key is PBKDF2-HMAC-SHA256(passphrase, salt, iterations, 32 bytes). The
// 40-byte header is the additional authenticated data.
const (
	magic           = "NOEMRX01"
	headerLen       = len(magic) + 16 + 4 + 12
	iterations      = 600_000
	maxIterations   = 10_000_000
	MinPassphrase   = 12
	maxPassphrase   = 1024
	encryptedSuffix = ".enc"
)

// ErrPassphrase is a wrong passphrase or a damaged archive
var ErrPassphrase = errors.New("wrong passphrase, or the archive is damaged")

// CheckPassphrase refuses passphrases too short to resist guessing
func CheckPassphrase(p string) error {
	if len(p) < MinPassphrase || len(p) > maxPassphrase {
		return fmt.Errorf("passphrase must be %d to %d characters", MinPassphrase, maxPassphrase)
	}
	return nil
}

// Lock encrypts an archive with a passphrase
func Lock(archive []byte, passphrase string) ([]byte, error) {
	if err := CheckPassphrase(passphrase); err != nil {
		return nil, err
	}
	header := make([]byte, headerLen)
	copy(header, magic)
	if _, err := rand.Read(header[len(magic) : len(magic)+16]); err != nil {
		return nil, err
	}
	binary.BigEndian.PutUint32(header[len(magic)+16:], iterations)
	if _, err := rand.Read(header[len(magic)+20:]); err != nil {
		return nil, err
	}
	aead, err := passphraseCipher(passphrase, header)
	if err != nil {
		return nil, err
	}
	return aead.Seal(header, header[len(magic)+20:], archive, header), nil
}

// Locked reports whether data is a passphrase-protected archive
func Locked(data []byte) bool {
	return len(data) >= headerLen && bytes.HasPrefix(data, []byte(magic))
}

// Unlock decrypts a passphrase-protected archive
func Unlock(data []byte, passphrase string) ([]byte, error) {
	if !Locked(data) {
		return nil, ErrPassphrase
	}
	header := data[:headerLen]
	if n := binary.BigEndian.Uint32(header[len(magic)+16:]); n == 0 || n > maxIterations {
		return nil, ErrPassphrase
	}
	aead, err := passphraseCipher(passphrase, header)
	if err != nil {
		return nil, err
	}
	out, err := aead.Open(nil, header[len(magic)+20:], data[headerLen:], header)
	if err != nil {
		return nil, ErrPassphrase
	}
	return out, nil
}

func passphraseCipher(passphrase string, header []byte) (cipher.AEAD, error) {
	salt := header[len(magic) : len(magic)+16]
	n := int(binary.BigEndian.Uint32(header[len(magic)+16:]))
	key, err := pbkdf2.Key(sha256.New, passphrase, salt, n, 32)
	if err != nil {
		return nil, fmt.Errorf("derive key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
