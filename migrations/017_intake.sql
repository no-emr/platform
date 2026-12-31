-- Intake (design.md §4.1, §4.4): sender labels, the inbox hold, the name used
-- by the wrong-person check, and reviews of facts.

-- Who sent a document: owner (the owner or anyone they allow to add),
-- verified (a key the host issued) or unknown. NULL: received before labels.
ALTER TABLE source_document ADD COLUMN sender TEXT CHECK (sender IN ('owner', 'verified', 'unknown'));

-- A held document is stored but not read by a model until the owner accepts it
ALTER TABLE source_document DROP CONSTRAINT source_document_processing_status_check;
ALTER TABLE source_document ADD CONSTRAINT source_document_processing_status_check
    CHECK (processing_status IN ('pending', 'processing', 'completed', 'failed', 'held'));

CREATE TABLE document_hold (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    source_id UUID NOT NULL,
    reason TEXT NOT NULL CHECK (reason IN ('unknown_sender', 'wrong_person')),
    held_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, source_id) REFERENCES source_document(tenant_id, id) ON DELETE CASCADE
);

CREATE INDEX idx_document_hold_source ON document_hold(tenant_id, source_id);

-- The owner's acceptance of a hold; declining is removing the document
CREATE TABLE hold_release (
    hold_id UUID PRIMARY KEY REFERENCES document_hold(id) ON DELETE CASCADE,
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    released_by TEXT NOT NULL,                 -- principal:<id>
    released_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- The record's name for the wrong-person check, sealed like identifiers
-- (purpose patient_identifier, record name:<patient_id>)
ALTER TABLE patient ADD COLUMN name_enc BYTEA;

-- A person's decision about a fact. A rejected fact leaves the current views;
-- the latest decision counts.
CREATE TABLE fact_review (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    patient_id UUID NOT NULL,
    fact_id UUID NOT NULL REFERENCES patient_fact(fact_id) ON DELETE CASCADE,
    decision TEXT NOT NULL CHECK (decision IN ('confirmed', 'corrected', 'rejected')),
    -- For corrected: the new version
    corrected_fact_id UUID REFERENCES patient_fact(fact_id) ON DELETE CASCADE,
    reviewed_by TEXT NOT NULL,
    reviewed_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CHECK ((decision = 'corrected') = (corrected_fact_id IS NOT NULL)),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patient(tenant_id, id) ON DELETE CASCADE
);

CREATE INDEX idx_fact_review_fact ON fact_review(tenant_id, fact_id, reviewed_at DESC);

ALTER TABLE document_hold ENABLE ROW LEVEL SECURITY;
ALTER TABLE hold_release ENABLE ROW LEVEL SECURITY;
ALTER TABLE fact_review ENABLE ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation_policy ON document_hold
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);
CREATE POLICY tenant_isolation_policy ON hold_release
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);
CREATE POLICY tenant_isolation_policy ON fact_review
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);

CREATE TRIGGER document_hold_append_only BEFORE UPDATE ON document_hold
    FOR EACH ROW EXECUTE FUNCTION reject_access_update();
CREATE TRIGGER hold_release_append_only BEFORE UPDATE ON hold_release
    FOR EACH ROW EXECUTE FUNCTION reject_access_update();
CREATE TRIGGER fact_review_append_only BEFORE UPDATE ON fact_review
    FOR EACH ROW EXECUTE FUNCTION reject_access_update();

GRANT SELECT, INSERT ON document_hold, hold_release, fact_review TO noemr_app;
-- Removing a document removes the reviews of its facts
GRANT SELECT, DELETE ON fact_review TO noemr_eraser;

-- Same columns as before: rejected facts drop out of every current view
CREATE OR REPLACE VIEW v_effective_facts AS
SELECT f.*
FROM patient_fact f
WHERE f.tenant_id = current_setting('app.tenant_id', true)::UUID
  AND NOT EXISTS (
      SELECT 1 FROM patient_fact s
      WHERE s.supersedes_fact_id = f.fact_id
        AND s.tenant_id = f.tenant_id
  )
  AND coalesce((
      SELECT r.decision FROM fact_review r
      WHERE r.fact_id = f.fact_id AND r.tenant_id = f.tenant_id
      ORDER BY r.reviewed_at DESC, r.id DESC LIMIT 1
  ), '') <> 'rejected';
