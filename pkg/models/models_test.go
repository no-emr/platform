package models

import (
	"testing"
	"time"
)

func TestTenant_Validate(t *testing.T) {
	if err := (&Tenant{Name: "Test Clinic"}).Validate(); err != nil {
		t.Errorf("valid tenant: %v", err)
	}
	if err := (&Tenant{}).Validate(); err == nil {
		t.Error("tenant without a name accepted")
	}
}

func TestDocumentJobRoundTrip(t *testing.T) {
	in := &DocumentJob{TenantID: "t", PatientID: "p", SourceID: "s", MimeType: "image/jpeg", ClientRef: "ref-1", ReceivedAt: time.Unix(0, 0).UTC()}
	data, err := in.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	out, err := DocumentJobFromJSON(data)
	if err != nil || *out != *in {
		t.Fatalf("round trip: %+v %v", out, err)
	}
}

func TestOrgType(t *testing.T) {
	for _, c := range []struct {
		org                       OrgType
		valid, professional, solo bool
	}{
		{OrgClinic, true, true, false},
		{OrgHospital, true, true, false},
		{OrgPharmacy, true, true, false},
		{OrgLaboratory, true, true, false},
		{OrgCareHome, true, true, false},
		{OrgCaregiver, true, false, false},
		{OrgIndividual, true, false, true},
		{"spa", false, false, false},
		{"", false, false, false},
	} {
		if c.org.Valid() != c.valid || c.org.Professional() != c.professional || c.org.SinglePatient() != c.solo {
			t.Errorf("%q: valid=%v professional=%v single=%v", c.org, c.org.Valid(), c.org.Professional(), c.org.SinglePatient())
		}
	}
}
