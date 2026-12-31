package access

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// ErrInvalidToken is returned for a sign-in token that fails verification
var ErrInvalidToken = errors.New("access: invalid sign-in token")

// Issuer is a configured OpenID Connect issuer and the audience its tokens must carry
type Issuer struct {
	URL      string
	Audience string
}

// Loopback reports whether an issuer is on this machine over plain http: the
// local development issuer. Only loopback issuers may skip https.
func (i Issuer) Loopback() bool {
	return strings.HasPrefix(i.URL, "http://localhost:") || strings.HasPrefix(i.URL, "http://127.0.0.1:")
}

// ParseIssuers reads "issuer_url|audience" entries. Issuers use https; plain
// http is accepted only on the loopback interface, for local development.
func ParseIssuers(entries []string) ([]Issuer, error) {
	var out []Issuer
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		url, aud, ok := strings.Cut(e, "|")
		is := Issuer{URL: url, Audience: aud}
		if !ok || aud == "" || (!strings.HasPrefix(url, "https://") && !is.Loopback()) {
			return nil, fmt.Errorf("invalid sign-in issuer entry (want https://issuer|audience)")
		}
		out = append(out, is)
	}
	return out, nil
}

// Identity is a verified sign-in
type Identity struct {
	Issuer  string
	Subject string
	// AuthenticatedAt is the auth_time claim, or the token's issue time when
	// the provider does not send auth_time
	AuthenticatedAt time.Time
}

// Verifier checks sign-in tokens: issuer, audience, signature and expiry
type Verifier struct {
	byIssuer map[string]*oidc.IDTokenVerifier
}

// NewVerifier discovers each issuer's signing keys. NoEMR stores the issuer
// and subject of a verified token, never the token.
func NewVerifier(ctx context.Context, issuers []Issuer) (*Verifier, error) {
	v := &Verifier{byIssuer: map[string]*oidc.IDTokenVerifier{}}
	for _, is := range issuers {
		provider, err := oidc.NewProvider(ctx, is.URL)
		if err != nil {
			return nil, fmt.Errorf("discover sign-in issuer: %w", err)
		}
		v.byIssuer[is.URL] = provider.Verifier(&oidc.Config{ClientID: is.Audience})
	}
	return v, nil
}

// NewStaticVerifier verifies tokens of one issuer against fixed keys (tests,
// and hosts whose issuer offers no discovery)
func NewStaticVerifier(is Issuer, keys oidc.KeySet) *Verifier {
	return &Verifier{byIssuer: map[string]*oidc.IDTokenVerifier{
		is.URL: oidc.NewVerifier(is.URL, keys, &oidc.Config{ClientID: is.Audience}),
	}}
}

// Verify checks a token and returns who signed in. The issuer named inside the
// token only picks which configured verifier checks it.
func (v *Verifier) Verify(ctx context.Context, raw string) (*Identity, error) {
	iss, err := unverifiedIssuer(raw)
	if err != nil {
		return nil, ErrInvalidToken
	}
	verifier, ok := v.byIssuer[iss]
	if !ok {
		return nil, ErrInvalidToken
	}
	tok, err := verifier.Verify(ctx, raw)
	if err != nil || tok.Subject == "" {
		return nil, ErrInvalidToken
	}
	id := &Identity{Issuer: tok.Issuer, Subject: tok.Subject, AuthenticatedAt: tok.IssuedAt}
	var claims struct {
		AuthTime int64 `json:"auth_time"`
	}
	if tok.Claims(&claims) == nil && claims.AuthTime > 0 {
		id.AuthenticatedAt = time.Unix(claims.AuthTime, 0)
	}
	return id, nil
}

// LooksLikeToken reports whether a bearer credential is a JWT rather than a key
func LooksLikeToken(raw string) bool { return strings.Count(raw, ".") == 2 }

func unverifiedIssuer(raw string) (string, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return "", errors.New("not a JWT")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", err
	}
	var claims struct {
		Issuer string `json:"iss"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return "", err
	}
	return claims.Issuer, nil
}
