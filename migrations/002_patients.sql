-- Patients and their identifiers.

-- One row per person per tenant. Identity comes from patient_identifier.
CREATE TABLE patient (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    date_of_birth DATE,
    sex TEXT CHECK (sex IN ('female', 'male', 'other', 'unknown')),
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- Target for composite foreign keys that pin child rows to the same tenant
    UNIQUE (tenant_id, id)
);

CREATE INDEX idx_patient_tenant ON patient(tenant_id);

CREATE TRIGGER update_patient_updated_at
    BEFORE UPDATE ON patient
    FOR EACH ROW
    EXECUTE FUNCTION update_updated_at_column();

-- An individual organization holds one patient, its owner. The advisory lock
-- serializes concurrent inserts for the same tenant.
CREATE FUNCTION patient_limit_check()
RETURNS TRIGGER AS $$
DECLARE
    kind TEXT;
BEGIN
    SELECT org_type INTO kind FROM tenants WHERE id = NEW.tenant_id;
    IF kind = 'individual' THEN
        PERFORM pg_advisory_xact_lock(hashtext('patient_limit:' || NEW.tenant_id::text));
        IF EXISTS (SELECT 1 FROM patient WHERE tenant_id = NEW.tenant_id) THEN
            RAISE EXCEPTION 'an individual record holds one patient (tenant %)', NEW.tenant_id USING ERRCODE = 'NE001';
        END IF;
    END IF;
    RETURN NEW;
END
$$ LANGUAGE plpgsql;

CREATE TRIGGER patient_limit_check
    BEFORE INSERT ON patient
    FOR EACH ROW
    EXECUTE FUNCTION patient_limit_check();

-- Identifiers are looked up by blind index (value_hash) and stored encrypted (value_enc).
-- value holds plaintext only when no vault is configured; `migrate encrypt-backfill` converts it.
CREATE TABLE patient_identifier (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    patient_id UUID NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('phone', 'email', 'mrn', 'external')),
    value TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    value_hash TEXT,
    value_enc BYTEA,
    UNIQUE (tenant_id, kind, value),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patient(tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT patient_identifier_phone_e164 CHECK (kind <> 'phone' OR value ~ '^\+[1-9][0-9]{7,14}$'),
    CONSTRAINT patient_identifier_stored_check
        CHECK (value IS NOT NULL OR (value_hash IS NOT NULL AND value_enc IS NOT NULL))
);

CREATE INDEX idx_patient_identifier_patient ON patient_identifier(tenant_id, patient_id);
CREATE UNIQUE INDEX idx_patient_identifier_hash
    ON patient_identifier(tenant_id, kind, value_hash) WHERE value_hash IS NOT NULL;

ALTER TABLE patient ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON patient
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);

ALTER TABLE patient_identifier ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON patient_identifier
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);

GRANT SELECT, INSERT, UPDATE ON patient TO noemr_app;
GRANT SELECT, INSERT ON patient_identifier TO noemr_app;
