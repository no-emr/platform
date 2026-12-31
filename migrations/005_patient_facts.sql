-- Append-only clinical facts with their envelope (docs/data-model/ENVELOPE.md),
-- and the views that derive current state from them.

-- A fact records what a source said at time ts. Rows are never updated:
-- corrections are new rows that point at the fact they replace via supersedes_fact_id.
CREATE TABLE patient_fact (
    fact_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    patient_id UUID NOT NULL,
    source_id UUID NOT NULL,
    ts TIMESTAMPTZ NOT NULL,                   -- clinical time (when it happened / was recorded), not ingest time
    fact_type TEXT NOT NULL REFERENCES canonical_tag(tag_id),
    raw_name TEXT NOT NULL,
    data JSONB NOT NULL DEFAULT '{}'::jsonb,
    tags TEXT[] NOT NULL CHECK (cardinality(tags) > 0),
    confidence DOUBLE PRECISION NOT NULL CHECK (confidence >= 0 AND confidence <= 1),
    external_codes JSONB NOT NULL DEFAULT '{}'::jsonb,
    pipeline_version TEXT,
    ontology_version TEXT,
    extraction_model TEXT,
    supersedes_fact_id UUID REFERENCES patient_fact(fact_id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    recorded_by TEXT,                          -- API key or token ID for writes outside extraction; never PHI
    assertion TEXT NOT NULL,
    subject TEXT NOT NULL DEFAULT 'patient',
    clinical_status TEXT,
    ts_source TEXT NOT NULL,
    value_num DOUBLE PRECISION,                -- value as written
    unit_raw TEXT,                             -- unit as written
    value_norm DOUBLE PRECISION,               -- value in unit_norm, computed in code
    unit_norm TEXT,                            -- canonical (UCUM) unit for the analyte
    analyte TEXT,                              -- recognized measurement (glucose, creatinine, ...)
    needs_review BOOLEAN NOT NULL DEFAULT FALSE,
    review_reasons TEXT[] NOT NULL DEFAULT '{}',
    local_id TEXT,                             -- extraction-scoped id (acn_med_001)
    source_index INTEGER,                      -- position of the fact in its source
    CHECK (fact_type LIKE 'FACT\_%'),
    CHECK (fact_type = ANY (tags)),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patient(tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, source_id) REFERENCES source_document(tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT patient_fact_assertion_check CHECK (assertion IN ('present', 'absent', 'possible', 'unknown')),
    CONSTRAINT patient_fact_subject_check CHECK (subject IN ('patient', 'family')),
    CONSTRAINT patient_fact_ts_source_check CHECK (ts_source IN ('stated', 'document', 'received')),
    CONSTRAINT patient_fact_status_check CHECK (
        CASE fact_type
            WHEN 'FACT_MEDICATION' THEN clinical_status IN ('active', 'stopped', 'on_hold', 'completed', 'unknown')
            WHEN 'FACT_CONDITION' THEN clinical_status IN ('active', 'resolved', 'remission', 'unknown')
            WHEN 'FACT_ALLERGY' THEN clinical_status IN ('active', 'resolved', 'unknown')
            ELSE clinical_status IS NULL
        END),
    CONSTRAINT patient_fact_review_check CHECK (needs_review = (cardinality(review_reasons) > 0)),
    CONSTRAINT patient_fact_quantity_check
        CHECK ((value_norm IS NULL) = (unit_norm IS NULL) AND (value_norm IS NULL OR value_num IS NOT NULL))
);

CREATE INDEX idx_patient_fact_timeline ON patient_fact(tenant_id, patient_id, ts DESC);
CREATE INDEX idx_patient_fact_type ON patient_fact(tenant_id, patient_id, fact_type);
CREATE INDEX idx_patient_fact_tags ON patient_fact USING gin(tags);
CREATE INDEX idx_patient_fact_data ON patient_fact USING gin(data jsonb_path_ops);
CREATE INDEX idx_patient_fact_source ON patient_fact(tenant_id, source_id);
CREATE UNIQUE INDEX idx_patient_fact_supersedes ON patient_fact(supersedes_fact_id) WHERE supersedes_fact_id IS NOT NULL;
CREATE INDEX idx_patient_fact_review ON patient_fact(tenant_id, patient_id) WHERE needs_review;
CREATE INDEX idx_patient_fact_analyte ON patient_fact(tenant_id, patient_id, analyte, ts DESC) WHERE analyte IS NOT NULL;

CREATE FUNCTION reject_patient_fact_update()
RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'patient_fact is append-only; insert a superseding fact instead (fact_id %)', OLD.fact_id;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER patient_fact_append_only
    BEFORE UPDATE ON patient_fact
    FOR EACH ROW
    EXECUTE FUNCTION reject_patient_fact_update();

ALTER TABLE patient_fact ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON patient_fact
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);

GRANT SELECT, INSERT ON patient_fact TO noemr_app;

-- Parses a date-like string; NULL when it is not a valid date
CREATE FUNCTION safe_date(value TEXT)
RETURNS DATE AS $$
BEGIN
    RETURN value::DATE;
EXCEPTION WHEN others THEN
    RETURN NULL;
END;
$$ LANGUAGE plpgsql STABLE;

-- Facts not replaced by a later correction, scoped to the session tenant.
-- Views filter on app.tenant_id explicitly because view owners bypass RLS (PG14 has no security_invoker).
CREATE VIEW v_effective_facts AS
SELECT f.*
FROM patient_fact f
WHERE f.tenant_id = current_setting('app.tenant_id', true)::UUID
  AND NOT EXISTS (
      SELECT 1 FROM patient_fact s
      WHERE s.supersedes_fact_id = f.fact_id
        AND s.tenant_id = f.tenant_id
  );

-- Current-state views. Facts flagged needs_review stay in them (an unverified
-- warfarin must still trigger interaction checks); callers surface the flag.

-- Current medications: the latest observation per drug (INN when known), kept if it
-- says the patient takes it (present) and it is active or of unknown status
CREATE VIEW v_current_medications AS
SELECT * FROM (
    SELECT DISTINCT ON (tenant_id, patient_id, lower(coalesce(data->>'drug_name_inn', data->>'drug_name_raw', raw_name)))
        *
    FROM v_effective_facts
    WHERE fact_type = 'FACT_MEDICATION' AND subject = 'patient'
    ORDER BY tenant_id, patient_id, lower(coalesce(data->>'drug_name_inn', data->>'drug_name_raw', raw_name)), ts DESC, created_at DESC
) latest
WHERE assertion = 'present' AND clinical_status IN ('active', 'unknown')
  AND coalesce(safe_date(data->>'end_date'), 'infinity'::DATE) >= CURRENT_DATE;

-- Active conditions: latest observation per condition, confirmed present, active or unknown status.
-- Suspected conditions (assertion possible) are queried separately.
CREATE VIEW v_active_conditions AS
SELECT * FROM (
    SELECT DISTINCT ON (tenant_id, patient_id, lower(coalesce(data->>'condition_raw', raw_name)))
        *
    FROM v_effective_facts
    WHERE fact_type = 'FACT_CONDITION' AND subject = 'patient'
    ORDER BY tenant_id, patient_id, lower(coalesce(data->>'condition_raw', raw_name)), ts DESC, created_at DESC
) latest
WHERE assertion = 'present' AND clinical_status IN ('active', 'unknown');

-- Allergies: latest observation per allergen, present and not resolved
CREATE VIEW v_allergies AS
SELECT * FROM (
    SELECT DISTINCT ON (tenant_id, patient_id, lower(coalesce(data->>'allergen', raw_name)))
        *
    FROM v_effective_facts
    WHERE fact_type = 'FACT_ALLERGY' AND subject = 'patient'
    ORDER BY tenant_id, patient_id, lower(coalesce(data->>'allergen', raw_name)), ts DESC, created_at DESC
) latest
WHERE assertion = 'present' AND clinical_status IN ('active', 'unknown');

GRANT SELECT ON v_effective_facts, v_current_medications, v_active_conditions, v_allergies TO noemr_app;
