package models

import (
	"fmt"
	"time"
)

// TenantStatus represents the status of a tenant
type TenantStatus string

const (
	TenantStatusActive    TenantStatus = "active"
	TenantStatusInactive  TenantStatus = "inactive"
	TenantStatusSuspended TenantStatus = "suspended"
)

// OrgType is the kind of care organization a tenant is. It is set at onboarding
// and never changes: it says who stands behind the record.
type OrgType string

const (
	OrgClinic     OrgType = "clinic"
	OrgHospital   OrgType = "hospital"
	OrgPharmacy   OrgType = "pharmacy"
	OrgLaboratory OrgType = "laboratory"
	OrgCareHome   OrgType = "care_home"
	// OrgCaregiver is a person or service looking after a few people (family, home care)
	OrgCaregiver OrgType = "caregiver"
	// OrgIndividual is a person keeping their own record; it holds one patient
	OrgIndividual OrgType = "individual"
)

// OrgTypes lists the valid organization types
var OrgTypes = []OrgType{OrgClinic, OrgHospital, OrgPharmacy, OrgLaboratory, OrgCareHome, OrgCaregiver, OrgIndividual}

// Valid reports whether o is a known organization type
func (o OrgType) Valid() bool {
	for _, t := range OrgTypes {
		if o == t {
			return true
		}
	}
	return false
}

// Professional reports whether the organization is a healthcare provider. Only
// professional organizations may issue keys with the clinician scope, whose
// writes are recorded as clinician-entered.
func (o OrgType) Professional() bool {
	switch o {
	case OrgClinic, OrgHospital, OrgPharmacy, OrgLaboratory, OrgCareHome:
		return true
	}
	return false
}

// SinglePatient reports whether the organization holds exactly one patient
func (o OrgType) SinglePatient() bool { return o == OrgIndividual }

// Rate limits of a tenant onboarded without its own (also the column defaults)
const (
	DefaultRateLimitPerHour = 3600
	DefaultRateLimitPerDay  = 50000
)

// Tenant is a care organization using the platform: the unit of data isolation,
// encryption keys and API keys. How the organization talks to its patients
// (channels, chat) is not part of the platform; clients keep that.
type Tenant struct {
	// Unique tenant ID (UUID)
	ID string `json:"id" db:"id"`

	// Tenant name
	Name string `json:"name" db:"name"`

	// OrgType is the kind of care organization (immutable after onboarding)
	OrgType OrgType `json:"org_type" db:"org_type"`

	// KMSKeyName is the tenant's own key-encryption key URI (vault.SetTenantKEK);
	// empty uses the platform key
	KMSKeyName string `json:"kms_key_name,omitempty" db:"kms_key_name"`

	// Tenant status
	Status TenantStatus `json:"status" db:"status"`

	// Requests allowed per hour and day (UTC) across the API and MCP; 0 is unlimited
	RateLimitPerHour int `json:"rate_limit_per_hour" db:"rate_limit_per_hour"`
	RateLimitPerDay  int `json:"rate_limit_per_day" db:"rate_limit_per_day"`

	// General settings (stored as JSONB in database)
	Settings map[string]interface{} `json:"settings,omitempty" db:"settings"`

	// Metadata (stored as JSONB in database)
	Metadata map[string]interface{} `json:"metadata,omitempty" db:"metadata"`

	// Timestamps
	CreatedAt time.Time `json:"created_at" db:"created_at"`
	UpdatedAt time.Time `json:"updated_at" db:"updated_at"`
}

// Validate checks if the tenant has all required fields
func (t *Tenant) Validate() error {
	if t.Name == "" {
		return fmt.Errorf("name is required")
	}
	return nil
}
