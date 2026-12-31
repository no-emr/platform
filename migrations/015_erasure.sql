-- Deletion by the owner, and removal of one document (design.md §3.7).

-- A record being deleted is locked: grants and keys stop (both require
-- 'active'), and only cancellation is allowed until the window ends.
ALTER TABLE tenants DROP CONSTRAINT tenants_status_check;
ALTER TABLE tenants ADD CONSTRAINT tenants_status_check
    CHECK (status IN ('active', 'suspended', 'inactive', 'deleting'));

CREATE TABLE record_deletion (
    tenant_id UUID PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
    patient_id UUID NOT NULL,
    requested_by TEXT NOT NULL,                -- principal:<id>
    requested_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    erase_after TIMESTAMPTZ NOT NULL,
    CHECK (erase_after > requested_at),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patient(tenant_id, id) ON DELETE CASCADE
);

CREATE INDEX idx_record_deletion_due ON record_deletion(erase_after);

ALTER TABLE record_deletion ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON record_deletion
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);

-- Cancelling deletes the request
GRANT SELECT, INSERT, DELETE ON record_deletion TO noemr_app;

-- What is left of a removed document: its ID and times, no content
CREATE TABLE document_tombstone (
    source_id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    patient_id UUID NOT NULL,
    received_at TIMESTAMPTZ NOT NULL,
    removed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    removed_by TEXT NOT NULL,                  -- principal:<id>
    facts_removed INTEGER NOT NULL CHECK (facts_removed >= 0),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patient(tenant_id, id) ON DELETE CASCADE
);

ALTER TABLE document_tombstone ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON document_tombstone
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);

CREATE TRIGGER document_tombstone_append_only
    BEFORE UPDATE ON document_tombstone
    FOR EACH ROW EXECUTE FUNCTION reject_access_update();

-- The application inserts tombstones only when it restores an export
GRANT SELECT, INSERT ON document_tombstone TO noemr_app;

-- noemr_eraser removes one document's content. It is used only by
-- internal/erase (pkg/db.WithTenant with this role), is bound by the same
-- row-level security, and is the only role besides the schema owner that may
-- delete facts or links. noemr_app still cannot.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'noemr_eraser') THEN
        CREATE ROLE noemr_eraser NOLOGIN NOSUPERUSER NOBYPASSRLS;
    END IF;
    IF NOT pg_has_role(CURRENT_USER, 'noemr_eraser', 'MEMBER') THEN
        EXECUTE format('GRANT noemr_eraser TO %I', CURRENT_USER);
    END IF;
END
$$;

GRANT USAGE ON SCHEMA public TO noemr_eraser;
GRANT SELECT, DELETE ON source_document, patient_fact, fact_link, extraction_log TO noemr_eraser;
GRANT SELECT, INSERT ON document_tombstone TO noemr_eraser;

CREATE FUNCTION reject_app_delete()
RETURNS TRIGGER AS $$
BEGIN
    IF current_user = 'noemr_app' THEN
        RAISE EXCEPTION '% rows are removed only by the eraser role', TG_TABLE_NAME;
    END IF;
    RETURN OLD;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER patient_fact_no_app_delete
    BEFORE DELETE ON patient_fact
    FOR EACH ROW EXECUTE FUNCTION reject_app_delete();
CREATE TRIGGER fact_link_no_app_delete
    BEFORE DELETE ON fact_link
    FOR EACH ROW EXECUTE FUNCTION reject_app_delete();
