-- Exports of a personal record (design.md §3.6): the archive is stored under the
-- record's keys at tenants/<tenant>/exports/<id> and removed when it expires.

CREATE TABLE record_export (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    patient_id UUID NOT NULL,
    requested_by TEXT NOT NULL,                -- principal:<id>
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    size_bytes BIGINT NOT NULL CHECK (size_bytes >= 0),
    sha256 TEXT NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    encrypted BOOLEAN NOT NULL,                -- with the owner's passphrase
    CHECK (expires_at > created_at),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patient(tenant_id, id) ON DELETE CASCADE
);

CREATE INDEX idx_record_export_expiry ON record_export(expires_at);

ALTER TABLE record_export ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON record_export
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);

GRANT SELECT, INSERT, DELETE ON record_export TO noemr_app;
