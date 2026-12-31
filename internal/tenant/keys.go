// Package tenant onboards and manages tenants (care organizations of any type:
// clinics, pharmacies, caregivers, individuals) and their API keys.
package tenant

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"sort"
)

// API key scopes
const (
	ScopeIngest    = "ingest"    // API: patients, documents, structured facts
	ScopeRead      = "read"      // API record reads and MCP read tools
	ScopeWrite     = "write"     // MCP write tools
	ScopeClinician = "clinician" // writes are recorded with origin "clinician" instead of "agent"
)

var validScopes = map[string]bool{ScopeIngest: true, ScopeRead: true, ScopeWrite: true, ScopeClinician: true}

// keyPrefix marks NoEMR keys so they are recognisable in secret scanners
const keyPrefix = "nmr_"

// GenerateKey returns a new random API key
func GenerateKey() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate key: %w", err)
	}
	return keyPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// HashKey returns the stored form of a key
func HashKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// NormalizeScopes validates, de-duplicates and sorts scopes
func NormalizeScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, fmt.Errorf("at least one scope is required")
	}
	seen := map[string]bool{}
	var out []string
	for _, s := range scopes {
		if !validScopes[s] {
			return nil, fmt.Errorf("unknown scope %q (valid: ingest, read, write, clinician)", s)
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out, nil
}

// HasScope reports whether scopes contains scope
func HasScope(scopes []string, scope string) bool {
	for _, s := range scopes {
		if s == scope {
			return true
		}
	}
	return false
}
