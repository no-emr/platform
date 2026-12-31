package tenant

import (
	"strings"
	"testing"

	"github.com/no-emr/platform/pkg/models"
)

func TestGenerateAndHashKey(t *testing.T) {
	a, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := GenerateKey()
	if a == b || !strings.HasPrefix(a, "nmr_") || len(a) < 40 {
		t.Errorf("keys = %q %q", a, b)
	}
	if len(HashKey(a)) != 64 || HashKey(a) == HashKey(b) {
		t.Error("hash wrong")
	}
}

func TestNormalizeScopes(t *testing.T) {
	got, err := NormalizeScopes([]string{"write", "read", "write"})
	if err != nil || strings.Join(got, ",") != "read,write" {
		t.Errorf("NormalizeScopes = %v, %v", got, err)
	}
	if _, err := NormalizeScopes(nil); err == nil {
		t.Error("empty scopes accepted")
	}
	if _, err := NormalizeScopes([]string{"admin"}); err == nil {
		t.Error("unknown scope accepted")
	}
	if !HasScope([]string{"read"}, "read") || HasScope([]string{"read"}, "write") {
		t.Error("HasScope wrong")
	}
}

func TestValidateTenant(t *testing.T) {
	tenant := func() *models.Tenant {
		tn := &models.Tenant{Name: "Clinic"}
		applyDefaults(tn)
		return tn
	}
	if err := validate(tenant()); err != nil {
		t.Errorf("valid tenant rejected: %v", err)
	}
	cases := map[string]func(*models.Tenant){
		"no name":             func(tn *models.Tenant) { tn.Name = "" },
		"bad status":          func(tn *models.Tenant) { tn.Status = "deleted" },
		"bad org type":        func(tn *models.Tenant) { tn.OrgType = "spa" },
		"negative rate limit": func(tn *models.Tenant) { tn.RateLimitPerDay = -1 },
	}
	for name, mutate := range cases {
		tn := tenant()
		mutate(tn)
		if err := validate(tn); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
