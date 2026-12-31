-- Grants, revocations and access-log entries that arrived with an imported
-- record (design.md §3.6). They are history only: nothing here gives access.

CREATE TABLE imported_history (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('grant', 'grant_revocation', 'access_log')),
    entry JSONB NOT NULL,                      -- the row as exported (IDs, roles, times; no clinical content)
    imported_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_imported_history_tenant ON imported_history(tenant_id, kind, imported_at);

ALTER TABLE imported_history ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON imported_history
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);

CREATE TRIGGER imported_history_append_only
    BEFORE UPDATE ON imported_history
    FOR EACH ROW EXECUTE FUNCTION reject_access_update();

GRANT SELECT, INSERT ON imported_history TO noemr_app;
