-- Care organizations (tenants), their API keys and encryption keys, and the
-- application role that row-level security applies to.

-- Services connect as the database owner but run every tenant-scoped transaction
-- as noemr_app (SET LOCAL ROLE noemr_app, see pkg/db.WithTenant). Owners and
-- superusers bypass RLS; noemr_app does not, so the policies actually apply.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'noemr_app') THEN
        CREATE ROLE noemr_app NOLOGIN NOSUPERUSER NOBYPASSRLS;
    END IF;
    IF NOT pg_has_role(CURRENT_USER, 'noemr_app', 'MEMBER') THEN
        EXECUTE format('GRANT noemr_app TO %I', CURRENT_USER);
    END IF;
END
$$;

GRANT USAGE ON SCHEMA public TO noemr_app;

CREATE FUNCTION update_updated_at_column()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TABLE tenants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(255) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended', 'inactive')),
    rate_limit_per_hour INTEGER DEFAULT 100,
    rate_limit_per_day INTEGER DEFAULT 1000,
    settings JSONB DEFAULT '{}'::jsonb,
    metadata JSONB DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- The tenant's own key-encryption key; NULL uses the platform default.
    -- Any URI scheme the deployment's vault.KeyWrapper understands.
    kms_key_name TEXT CHECK (kms_key_name IS NULL OR kms_key_name ~ '^[a-z][a-z0-9+.-]*://[^[:space:]]+$'),
    org_type TEXT NOT NULL DEFAULT 'clinic' CHECK (org_type IN (
        'clinic', 'hospital', 'pharmacy', 'laboratory', 'care_home', 'caregiver', 'individual'))
);

COMMENT ON TABLE tenants IS
'Care organizations: the unit of isolation (RLS), encryption keys and API keys. How an organization talks to patients is not stored here.';
COMMENT ON COLUMN tenants.org_type IS
'Care organization type: clinic | hospital | pharmacy | laboratory | care_home | caregiver | individual.
Immutable after onboarding. individual holds one patient (the record owner).';

CREATE INDEX idx_tenants_status ON tenants(status);

CREATE TRIGGER update_tenants_updated_at
    BEFORE UPDATE ON tenants
    FOR EACH ROW
    EXECUTE FUNCTION update_updated_at_column();

CREATE FUNCTION tenants_org_type_immutable()
RETURNS TRIGGER AS $$
BEGIN
    IF NEW.org_type IS DISTINCT FROM OLD.org_type THEN
        RAISE EXCEPTION 'tenants.org_type cannot change (tenant %)', OLD.id USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$ LANGUAGE plpgsql;

CREATE TRIGGER tenants_org_type_immutable
    BEFORE UPDATE OF org_type ON tenants
    FOR EACH ROW
    EXECUTE FUNCTION tenants_org_type_immutable();

GRANT SELECT ON tenants TO noemr_app;

-- Per-tenant API keys. Only the SHA-256 of the key is stored; the key is shown once at creation.
-- Read before the tenant is known (authentication), so no RLS and no noemr_app grant.
CREATE TABLE api_key (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    key_hash TEXT NOT NULL UNIQUE CHECK (key_hash ~ '^[0-9a-f]{64}$'),
    key_prefix TEXT NOT NULL,                 -- first characters of the key, for identification
    label TEXT NOT NULL DEFAULT '',
    scopes TEXT[] NOT NULL CHECK (cardinality(scopes) > 0 AND scopes <@ ARRAY['ingest', 'read', 'write', 'clinician']),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ
);

CREATE INDEX idx_api_key_tenant ON api_key(tenant_id);

-- Wrapped tenant keys (docs/security/ENCRYPTION.md). purpose=data: AES-256-GCM data keys
-- (versioned, rotatable); purpose=index: the HMAC key for blind indexes (never rotated).
-- Only services connecting as the schema owner read this table; noemr_app has no grant.
CREATE TABLE tenant_key (
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    purpose TEXT NOT NULL CHECK (purpose IN ('data', 'index')),
    version INTEGER NOT NULL CHECK (version > 0),
    kek_uri TEXT NOT NULL,
    wrapped_key BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    retired_at TIMESTAMPTZ,
    PRIMARY KEY (tenant_id, purpose, version),
    CHECK (purpose = 'data' OR version = 1)
);
