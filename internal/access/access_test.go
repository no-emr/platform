package access

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/no-emr/platform/internal/ingest"
)

func TestGrantAllows(t *testing.T) {
	all := []Action{ActionRead, ActionReadSummary, ActionDocumentStatus, ActionWrite, ActionManage, ActionReadAccessLog,
		ActionExport, ActionShare, ActionDelete, ActionCancelDeletion}
	tests := []struct {
		grant Grant
		want  []Action
	}{
		{Grant{Role: RoleOwner, Scope: ScopeRecord}, all},
		{Grant{Role: RoleCustodian, Scope: ScopeRecord}, all},
		{Grant{Role: RoleCaregiver, Scope: ScopeRecord}, []Action{ActionRead, ActionReadSummary, ActionDocumentStatus, ActionWrite}},
		{Grant{Role: RoleViewer, Scope: ScopeRecord}, []Action{ActionRead, ActionReadSummary, ActionDocumentStatus}},
		{Grant{Role: RoleApp, Scope: ScopeRecord}, []Action{ActionRead, ActionReadSummary, ActionDocumentStatus}},
		{Grant{Role: RoleApp, Scope: ScopeRecord, CanWrite: true}, []Action{ActionRead, ActionReadSummary, ActionDocumentStatus, ActionWrite}},
		{Grant{Role: RoleCaregiver, Scope: ScopeSummary}, []Action{ActionReadSummary}},
		{Grant{Role: RoleViewer, Scope: ScopeSummary}, []Action{ActionReadSummary}},
		{Grant{Role: "stranger", Scope: ScopeRecord}, nil},
	}
	for _, tt := range tests {
		for _, a := range all {
			want := false
			for _, w := range tt.want {
				want = want || w == a
			}
			if got := tt.grant.allows(a); got != want {
				t.Errorf("%s/%s can_write=%v %s = %v, want %v", tt.grant.Role, tt.grant.Scope, tt.grant.CanWrite, a, got, want)
			}
		}
	}
}

func TestKeyPolicy(t *testing.T) {
	tests := []struct {
		scopes []string
		action Action
		want   bool
	}{
		{[]string{"read"}, ActionRead, true},
		{[]string{"ingest"}, ActionRead, false},
		{[]string{"ingest"}, ActionDocumentStatus, true},
		{[]string{"ingest"}, ActionWrite, true},
		{[]string{"write"}, ActionWrite, true},
		{[]string{"read"}, ActionWrite, false},
		{[]string{"clinician"}, ActionWrite, false},
		{[]string{"read", "ingest", "write", "clinician"}, ActionManage, false},
		{[]string{"read", "ingest", "write", "clinician"}, ActionReadAccessLog, false},
		{[]string{"read"}, ActionReadSummary, true},
		{[]string{"ingest", "write", "clinician"}, ActionReadSummary, false},
		{[]string{"read", "ingest", "write", "clinician"}, ActionExport, false},
		{[]string{"read", "ingest", "write", "clinician"}, ActionShare, false},
		{[]string{"read", "ingest", "write", "clinician"}, ActionDelete, false},
		{[]string{"read", "ingest", "write", "clinician"}, ActionCancelDeletion, false},
	}
	for _, tt := range tests {
		if got := KeyMay(Key("key:k", "t1", tt.scopes), tt.action) == nil; got != tt.want {
			t.Errorf("%v %s = %v", tt.scopes, tt.action, got)
		}
	}
	if KeyMay(Person("p1"), ActionRead) == nil || KeyMay(Key("key:k", "", []string{"read"}), ActionRead) == nil {
		t.Error("KeyMay allowed a principal or a key without an organization")
	}
	if got := KeyScopes(ActionWrite); len(got) != 2 || got[0] != "ingest" || got[1] != "write" {
		t.Errorf("KeyScopes(write) = %v", got)
	}
}

func TestDecisionActor(t *testing.T) {
	tests := []struct {
		d    Decision
		want ingest.Actor
	}{
		{Decision{Caller: Key("key:k1", "t", []string{"ingest"})}, ingest.Actor{ID: "key:k1", Origin: ingest.OriginAPI}},
		{Decision{Caller: Key("key:k1", "t", []string{"write", "clinician"})}, ingest.Actor{ID: "key:k1", Origin: ingest.OriginClinician}},
		{Decision{Caller: Person("p1"), Role: RoleCaregiver}, ingest.Actor{ID: "principal:p1", Origin: OriginPerson}},
		{Decision{Caller: Person("p2"), Role: RoleApp}, ingest.Actor{ID: "principal:p2", Origin: ingest.OriginAgent}},
	}
	for _, tt := range tests {
		if got := tt.d.Actor(ingest.OriginAPI); got != tt.want {
			t.Errorf("Actor = %+v, want %+v", got, tt.want)
		}
	}
}

func TestGrantActive(t *testing.T) {
	now := time.Now()
	past, future := now.Add(-time.Hour), now.Add(time.Hour)
	tests := []struct {
		g    Grant
		want bool
	}{
		{Grant{StartsAt: past}, true},
		{Grant{StartsAt: future}, false},
		{Grant{StartsAt: past, ExpiresAt: &past}, false},
		{Grant{StartsAt: past, ExpiresAt: &future}, true},
		{Grant{StartsAt: past, RevokedAt: &past}, false},
	}
	for i, tt := range tests {
		if got := tt.g.Active(now); got != tt.want {
			t.Errorf("case %d: Active = %v", i, got)
		}
	}
}

func TestParseIssuers(t *testing.T) {
	got, err := ParseIssuers([]string{"https://a.example|app", " ", "https://b.example|x|y"})
	if err != nil || len(got) != 2 || got[0].Audience != "app" || got[1].Audience != "x|y" {
		t.Errorf("issuers = %+v %v", got, err)
	}
	// Plain http only on the loopback interface (the local development issuer)
	if got, err := ParseIssuers([]string{"http://localhost:8087|noemr-local", "http://127.0.0.1:9000|x"}); err != nil || len(got) != 2 || !got[0].Loopback() {
		t.Errorf("loopback = %+v %v", got, err)
	}
	for _, bad := range []string{"http://a.example|app", "http://localhost.example.com|app", "http://localhost|app", "https://a.example", "https://a.example|"} {
		if _, err := ParseIssuers([]string{bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestVerifier(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	v := NewStaticVerifier(Issuer{URL: "https://issuer.example", Audience: "noemr"}, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}})
	sign := func(k *rsa.PrivateKey, iss, sub, aud string, exp time.Time) string {
		s, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: k}, nil)
		raw, _ := jwt.Signed(s).Claims(jwt.Claims{Issuer: iss, Subject: sub, Audience: jwt.Audience{aud},
			IssuedAt: jwt.NewNumericDate(time.Now()), Expiry: jwt.NewNumericDate(exp)}).Serialize()
		return raw
	}
	ctx, soon := context.Background(), time.Now().Add(time.Hour)
	id, err := v.Verify(ctx, sign(key, "https://issuer.example", "u1", "noemr", soon))
	if err != nil || id.Subject != "u1" || id.Issuer != "https://issuer.example" {
		t.Fatalf("valid token = %+v %v", id, err)
	}
	for name, raw := range map[string]string{
		"wrong key":      sign(other, "https://issuer.example", "u1", "noemr", soon),
		"wrong audience": sign(key, "https://issuer.example", "u1", "other", soon),
		"expired":        sign(key, "https://issuer.example", "u1", "noemr", time.Now().Add(-time.Minute)),
		"unknown issuer": sign(key, "https://evil.example", "u1", "noemr", soon),
		"no subject":     sign(key, "https://issuer.example", "", "noemr", soon),
		"not a token":    "nmr_abc",
	} {
		if _, err := v.Verify(ctx, raw); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if !LooksLikeToken("a.b.c") || LooksLikeToken("nmr_abc") {
		t.Error("LooksLikeToken")
	}
}
