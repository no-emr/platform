-- Share links (design.md §3.5). A share is a summary-scope grant to a
-- share_link principal, so expiry, ending and logging work as for any grant.
-- The fixed copy it carries is encrypted with a key that only the link holds.

CREATE TABLE share (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    patient_id UUID NOT NULL,
    grant_id UUID NOT NULL UNIQUE REFERENCES access_grant(id) ON DELETE CASCADE,
    principal_id UUID NOT NULL REFERENCES principal(id) ON DELETE CASCADE,
    created_by TEXT NOT NULL,                  -- principal:<id>
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    -- pbkdf2-sha256$<iterations>$<salt>$<hash>, base64url; NULL without a passcode
    passcode_hash TEXT,
    max_failures INTEGER NOT NULL DEFAULT 5 CHECK (max_failures > 0),
    size_bytes BIGINT NOT NULL CHECK (size_bytes >= 0),
    left_out INTEGER NOT NULL DEFAULT 0 CHECK (left_out >= 0),
    CHECK (expires_at > created_at),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patient(tenant_id, id) ON DELETE CASCADE
);

CREATE INDEX idx_share_patient ON share(tenant_id, patient_id, created_at DESC);

-- The documents a share's copy includes; removing one of them ends the share
CREATE TABLE share_source (
    share_id UUID NOT NULL REFERENCES share(id) ON DELETE CASCADE,
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    source_id UUID NOT NULL,
    PRIMARY KEY (share_id, source_id)
);

CREATE INDEX idx_share_source_source ON share_source(tenant_id, source_id);

-- Wrong passcodes, counted for the life of the share
CREATE TABLE share_failure (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    share_id UUID NOT NULL REFERENCES share(id) ON DELETE CASCADE,
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_share_failure_share ON share_failure(share_id);

ALTER TABLE share ENABLE ROW LEVEL SECURITY;
ALTER TABLE share_source ENABLE ROW LEVEL SECURITY;
ALTER TABLE share_failure ENABLE ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation_policy ON share
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);
CREATE POLICY tenant_isolation_policy ON share_source
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);
CREATE POLICY tenant_isolation_policy ON share_failure
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);

-- Opening a link happens before its record is known: with app.share_id set,
-- that one share and its failures are visible, and a failure can be added
CREATE POLICY share_by_id ON share FOR SELECT
    USING (id = NULLIF(current_setting('app.share_id', true), '')::UUID);
CREATE POLICY share_failure_by_share ON share_failure
    USING (share_id = NULLIF(current_setting('app.share_id', true), '')::UUID)
    WITH CHECK (share_id = NULLIF(current_setting('app.share_id', true), '')::UUID);

CREATE TRIGGER share_append_only
    BEFORE UPDATE ON share
    FOR EACH ROW EXECUTE FUNCTION reject_access_update();
CREATE TRIGGER share_failure_append_only
    BEFORE UPDATE ON share_failure
    FOR EACH ROW EXECUTE FUNCTION reject_access_update();

GRANT SELECT, INSERT ON share, share_source, share_failure TO noemr_app;

-- Removing a document ends the shares that include it
GRANT SELECT ON share, share_source, access_grant TO noemr_eraser;
GRANT SELECT, INSERT ON grant_revocation TO noemr_eraser;

-- The viewer's typed name when a share link is opened; not verified
ALTER TABLE access_log ADD COLUMN viewer_name TEXT CHECK (char_length(viewer_name) <= 100);
