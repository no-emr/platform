package mcp

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/no-emr/platform/internal/access"
	"github.com/no-emr/platform/internal/tenant"
)

// HashToken returns the configured form of a bearer token
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// SignIn turns a sign-in token into a principal: Verify checks it against
// the configured OpenID Connect issuers (access.Verifier); Principals records
// who signed in (access.Service.SignIn)
type SignIn struct {
	Verifier interface {
		Verify(ctx context.Context, raw string) (*access.Identity, error)
	}
	Principals interface {
		SignIn(ctx context.Context, issuer, subject string) (string, error)
	}
}

// ResourceMetadata describes the MCP endpoint for clients that sign people in
// (RFC 9728): which issuers' tokens it accepts. resource is the endpoint's
// public URL.
func ResourceMetadata(resource string, issuers []string) *oauthex.ProtectedResourceMetadata {
	return &oauthex.ProtectedResourceMetadata{Resource: resource, AuthorizationServers: issuers,
		BearerMethodsSupported: []string{"header"}, ResourceName: "NoEMR"}
}

// KeyAuthenticator resolves tenant API keys (implemented by tenant.Store)
type KeyAuthenticator interface {
	Authenticate(ctx context.Context, key string) (*tenant.Principal, error)
}

type staticToken struct {
	hash   string
	tenant string
	scopes []string
}

// NewTokenVerifier verifies bearer tokens. Static entries
// "sha256hex:tenant_id[:scope+scope]" (default scope read) are checked first,
// then sign-in tokens through signIn (may be nil), then tenant API keys
// through keys (may be nil). A key's tenant goes in TokenInfo.Extra["tenant_id"]
// and its scopes in TokenInfo.Scopes; a signed-in person's principal goes in
// Extra["principal_id"], and their grants decide what they may do.
func NewTokenVerifier(entries []string, keys KeyAuthenticator, signIn *SignIn) (auth.TokenVerifier, error) {
	var static []staticToken
	for _, e := range entries {
		parts := strings.Split(strings.TrimSpace(e), ":")
		if len(parts) < 2 || len(parts) > 3 || len(parts[0]) != 64 || parts[1] == "" {
			return nil, fmt.Errorf("invalid MCP token entry (want sha256hex:tenant_id[:scope+scope])")
		}
		scopes := []string{tenant.ScopeRead}
		if len(parts) == 3 {
			normalized, err := tenant.NormalizeScopes(strings.Split(parts[2], "+"))
			if err != nil {
				return nil, fmt.Errorf("invalid MCP token entry: %w", err)
			}
			scopes = normalized
		}
		static = append(static, staticToken{strings.ToLower(parts[0]), parts[1], scopes})
	}
	if len(static) == 0 && keys == nil && signIn == nil {
		return nil, fmt.Errorf("no MCP tokens, sign-in issuers or API key store configured")
	}
	return func(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		// Keys do not expire, but the SDK requires an expiration; each request is re-verified,
		// so a short validity window is enough and revocation still applies immediately
		expires := time.Now().Add(5 * time.Minute)
		got := HashToken(token)
		for _, e := range static {
			if subtle.ConstantTimeCompare([]byte(got), []byte(e.hash)) == 1 {
				return &auth.TokenInfo{UserID: "token:" + e.hash[:12], Scopes: e.scopes, Expiration: expires,
					Extra: map[string]any{"tenant_id": e.tenant}}, nil
			}
		}
		if signIn != nil && access.LooksLikeToken(token) {
			id, err := signIn.Verifier.Verify(ctx, token)
			if err != nil {
				return nil, auth.ErrInvalidToken
			}
			principalID, err := signIn.Principals.SignIn(ctx, id.Issuer, id.Subject)
			if err != nil {
				return nil, err
			}
			return &auth.TokenInfo{UserID: "principal:" + principalID, Expiration: expires,
				Extra: map[string]any{"principal_id": principalID, "signed_in_at": id.AuthenticatedAt.Unix()}}, nil
		}
		if keys != nil {
			p, err := keys.Authenticate(ctx, token)
			if errors.Is(err, tenant.ErrNotFound) {
				return nil, auth.ErrInvalidToken
			}
			if err != nil {
				return nil, err
			}
			return &auth.TokenInfo{UserID: "key:" + p.KeyID, Scopes: p.Scopes, Expiration: expires,
				Extra: map[string]any{"tenant_id": p.TenantID}}, nil
		}
		return nil, auth.ErrInvalidToken
	}, nil
}
