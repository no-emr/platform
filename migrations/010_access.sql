-- People and apps (principals), grants to records, claiming, and the access log.
-- docs/design.md §3.2 to §3.4.

-- A principal signs in through an OpenID Connect issuer. NoEMR stores the issuer
-- and subject only: no passwords, no tokens. Read before any record is known
-- (sign-in), so, like api_key, no RLS and no noemr_app grant.
CREATE TABLE principal (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    kind TEXT NOT NULL DEFAULT 'person' CHECK (kind IN ('person', 'app', 'share_link')),
    issuer TEXT,
    subject TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ,
    UNIQUE (issuer, subject),
    CHECK (kind = 'share_link' OR (issuer IS NOT NULL AND subject IS NOT NULL))
);

COMMENT ON TABLE principal IS
'People and apps that sign in (issuer + subject from the sign-in provider). No passwords or tokens.';

-- A grant says who may do what with one record, and until when. Append-only:
-- ending a grant is a grant_revocation row.
CREATE TABLE access_grant (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    patient_id UUID NOT NULL REFERENCES patient(id) ON DELETE CASCADE,
    principal_id UUID NOT NULL REFERENCES principal(id) ON DELETE CASCADE,
    role TEXT NOT NULL CHECK (role IN ('owner', 'custodian', 'caregiver', 'viewer', 'app')),
    scope TEXT NOT NULL DEFAULT 'record' CHECK (scope IN ('record', 'summary')),
    can_write BOOLEAN NOT NULL DEFAULT FALSE,
    -- The legal authority a custodian relies on, as they stated it; not verified
    legal_authority TEXT,
    starts_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ,
    granted_by TEXT NOT NULL,                  -- principal:<id>, key:<id> or operator
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (role = 'app' OR NOT can_write),     -- other roles' rights are fixed
    CHECK (role <> 'app' OR expires_at IS NOT NULL),
    CHECK (role NOT IN ('owner', 'custodian') OR scope = 'record'),
    CHECK (role = 'custodian' OR legal_authority IS NULL),
    CHECK (expires_at IS NULL OR expires_at > starts_at)
);

CREATE INDEX idx_access_grant_principal ON access_grant(principal_id, patient_id);
CREATE INDEX idx_access_grant_patient ON access_grant(tenant_id, patient_id);

CREATE TABLE grant_revocation (
    grant_id UUID PRIMARY KEY REFERENCES access_grant(id) ON DELETE CASCADE,
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    revoked_by TEXT NOT NULL,
    revoked_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- One-time invitation from a custodian to the record's owner. Only the hash of
-- the token is stored. Accepting needs the owner's sign-in; the custodian then confirms.
CREATE TABLE claim_invitation (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    patient_id UUID NOT NULL REFERENCES patient(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE CHECK (token_hash ~ '^[0-9a-f]{64}$'),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    accepted_by UUID REFERENCES principal(id) ON DELETE CASCADE,
    accepted_at TIMESTAMPTZ,
    confirmed_at TIMESTAMPTZ,
    CHECK ((accepted_by IS NULL) = (accepted_at IS NULL)),
    CHECK (confirmed_at IS NULL OR accepted_at IS NOT NULL)
);

CREATE INDEX idx_claim_invitation_patient ON claim_invitation(tenant_id, patient_id);

-- Every read of a record: who or which key, under which grant, what was opened,
-- and when. Identifiers only, never clinical content. Append-only.
CREATE TABLE access_log (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    patient_id UUID NOT NULL REFERENCES patient(id) ON DELETE CASCADE,
    actor TEXT NOT NULL,                       -- principal:<id>, key:<id> or local
    grant_id UUID REFERENCES access_grant(id) ON DELETE CASCADE,
    action TEXT NOT NULL,
    resource TEXT NOT NULL,                    -- route or tool name
    target_id TEXT,                            -- the fact or document opened, if one
    at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_access_log_patient ON access_log(tenant_id, patient_id, at DESC);

CREATE FUNCTION reject_access_update()
RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION '% is append-only', TG_TABLE_NAME;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER access_grant_append_only BEFORE UPDATE ON access_grant
    FOR EACH ROW EXECUTE FUNCTION reject_access_update();
CREATE TRIGGER grant_revocation_append_only BEFORE UPDATE ON grant_revocation
    FOR EACH ROW EXECUTE FUNCTION reject_access_update();
CREATE TRIGGER access_log_append_only BEFORE UPDATE ON access_log
    FOR EACH ROW EXECUTE FUNCTION reject_access_update();

-- Row-level security. A grant is found before the record is known, so besides
-- the tenant policy a principal may read its own grants (app.principal_id), and
-- a claim invitation may be read by the hash of its token (app.claim_token_hash).
-- Both settings are transaction-local, set by pkg/db like app.tenant_id.
ALTER TABLE access_grant ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON access_grant
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);
CREATE POLICY principal_own_grants ON access_grant FOR SELECT
    USING (principal_id = NULLIF(current_setting('app.principal_id', true), '')::UUID);

ALTER TABLE grant_revocation ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON grant_revocation
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);
CREATE POLICY principal_own_grants ON grant_revocation FOR SELECT
    USING (grant_id IN (SELECT id FROM access_grant
                        WHERE principal_id = NULLIF(current_setting('app.principal_id', true), '')::UUID));

ALTER TABLE claim_invitation ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON claim_invitation
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);
CREATE POLICY claim_by_token ON claim_invitation FOR SELECT
    USING (token_hash = NULLIF(current_setting('app.claim_token_hash', true), ''));

ALTER TABLE access_log ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON access_log
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);

GRANT SELECT, INSERT ON access_grant, grant_revocation, access_log TO noemr_app;
GRANT SELECT, INSERT ON claim_invitation TO noemr_app;
GRANT UPDATE (accepted_by, accepted_at, confirmed_at) ON claim_invitation TO noemr_app;

-- Facts and links written by a signed-in person
ALTER TABLE fact_link DROP CONSTRAINT fact_link_origin_check;
ALTER TABLE fact_link ADD CONSTRAINT fact_link_origin_check
    CHECK (origin IN ('extraction', 'agent', 'clinician', 'api', 'person'));
