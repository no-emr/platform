-- Typed links between facts. Append-only, like facts.

-- "source <link_type> target". Link types come from ontology/canonical-tags.md (Fact Link Types)
-- and are validated by the application. A link points at fact versions; v_effective_links
-- follows supersession so links survive corrections.
CREATE TABLE fact_link (
    link_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    patient_id UUID NOT NULL,
    source_fact_id UUID NOT NULL REFERENCES patient_fact(fact_id) ON DELETE CASCADE,
    target_fact_id UUID NOT NULL REFERENCES patient_fact(fact_id) ON DELETE CASCADE,
    link_type TEXT NOT NULL CHECK (link_type ~ '^[a-z][a-z_]*[a-z]$'),
    rationale TEXT,
    confidence DOUBLE PRECISION NOT NULL CHECK (confidence >= 0 AND confidence <= 1),
    origin TEXT NOT NULL DEFAULT 'extraction' CHECK (origin IN ('extraction', 'agent', 'clinician', 'api')),
    source_id UUID,                                       -- document whose extraction stated the link
    ontology_version TEXT,
    retracts_link_id UUID REFERENCES fact_link(link_id),  -- set on a retraction row
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    recorded_by TEXT,                                     -- API key or token ID; never PHI
    CHECK (source_fact_id <> target_fact_id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patient(tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, source_id) REFERENCES source_document(tenant_id, id) ON DELETE CASCADE
);

CREATE INDEX idx_fact_link_source ON fact_link(tenant_id, source_fact_id);
CREATE INDEX idx_fact_link_target ON fact_link(tenant_id, target_fact_id);
CREATE INDEX idx_fact_link_patient ON fact_link(tenant_id, patient_id, link_type);
CREATE UNIQUE INDEX idx_fact_link_retracts ON fact_link(retracts_link_id) WHERE retracts_link_id IS NOT NULL;

CREATE FUNCTION reject_fact_link_update()
RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'fact_link is append-only; insert a retraction row instead (link_id %)', OLD.link_id;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER fact_link_append_only
    BEFORE UPDATE ON fact_link
    FOR EACH ROW
    EXECUTE FUNCTION reject_fact_link_update();

ALTER TABLE fact_link ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON fact_link
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);

GRANT SELECT, INSERT ON fact_link TO noemr_app;

-- Latest version of a fact, following supersedes_fact_id forward (runs as the caller, so RLS applies)
CREATE FUNCTION effective_fact_id(fact UUID)
RETURNS UUID AS $$
    WITH RECURSIVE chain AS (
        SELECT fact_id, 0 AS depth FROM patient_fact WHERE fact_id = fact
        UNION ALL
        SELECT p.fact_id, c.depth + 1
        FROM patient_fact p JOIN chain c ON p.supersedes_fact_id = c.fact_id
        WHERE c.depth < 100
    )
    SELECT fact_id FROM chain ORDER BY depth DESC LIMIT 1
$$ LANGUAGE sql STABLE;

-- Links between effective facts, excluding retractions and retracted links, de-duplicated
-- per (source, target, type) keeping the most confident statement
CREATE VIEW v_effective_links AS
SELECT DISTINCT ON (tenant_id, source_fact_id, target_fact_id, link_type) *
FROM (
    SELECT l.link_id, l.tenant_id, l.patient_id,
           effective_fact_id(l.source_fact_id) AS source_fact_id,
           effective_fact_id(l.target_fact_id) AS target_fact_id,
           l.link_type, l.rationale, l.confidence, l.origin, l.source_id, l.created_at, l.recorded_by
    FROM fact_link l
    WHERE l.tenant_id = current_setting('app.tenant_id', true)::UUID
      AND l.retracts_link_id IS NULL
      AND NOT EXISTS (SELECT 1 FROM fact_link r WHERE r.retracts_link_id = l.link_id)
) resolved
WHERE source_fact_id <> target_fact_id
ORDER BY tenant_id, source_fact_id, target_fact_id, link_type, confidence DESC, created_at DESC;

GRANT SELECT ON v_effective_links TO noemr_app;
