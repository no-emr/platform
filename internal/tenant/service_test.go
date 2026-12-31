package tenant

import (
	"errors"
	"testing"

	"github.com/no-emr/platform/pkg/models"
)

func TestValidateOrgTypeAndScopes(t *testing.T) {
	tn := &models.Tenant{Name: "x"}
	applyDefaults(tn)
	if tn.OrgType != models.OrgIndividual {
		t.Errorf("default org_type = %q", tn.OrgType)
	}
	if err := validate(tn); err != nil {
		t.Errorf("validate default = %v", err)
	}
	tn.OrgType = "spa"
	var verr *ValidationError
	if err := validate(tn); !errors.As(err, &verr) {
		t.Errorf("unknown org_type = %v", err)
	}

	for _, c := range []struct {
		org    models.OrgType
		scopes []string
		ok     bool
	}{
		{models.OrgClinic, []string{ScopeRead, ScopeClinician}, true},
		{models.OrgPharmacy, []string{ScopeClinician}, true},
		{models.OrgCaregiver, []string{ScopeClinician}, false},
		{models.OrgIndividual, []string{ScopeWrite, ScopeClinician}, false},
		{models.OrgIndividual, []string{ScopeIngest, ScopeRead, ScopeWrite}, true},
	} {
		if err := checkScopes(c.org, c.scopes); (err == nil) != c.ok {
			t.Errorf("%s %v: err = %v", c.org, c.scopes, err)
		}
	}
}
