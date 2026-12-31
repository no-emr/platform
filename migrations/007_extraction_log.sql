-- One row per extraction attempt, including failures.

CREATE TABLE extraction_log (
    log_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    source_id UUID NOT NULL,
    patient_id UUID,
    started_at TIMESTAMPTZ NOT NULL,
    completed_at TIMESTAMPTZ,
    status TEXT NOT NULL CHECK (status IN ('completed', 'partial', 'failed')),
    source_type TEXT,
    extraction_model TEXT,
    prompt_version TEXT,
    ontology_version TEXT,
    facts_extracted INTEGER NOT NULL DEFAULT 0,
    facts_stored INTEGER NOT NULL DEFAULT 0,
    rejected_tags TEXT[] NOT NULL DEFAULT '{}',
    rejected_facts INTEGER NOT NULL DEFAULT 0,
    tokens_input INTEGER,
    tokens_output INTEGER,
    duration_ms BIGINT,
    -- raw_output, raw_output_text and summary hold plaintext only when no vault is
    -- configured; otherwise the model output, notes and summary are in payload_enc
    raw_output JSONB,                          -- the model's JSON, verbatim, when it parsed
    raw_output_text TEXT,                      -- the model's output when it was not valid JSON
    summary TEXT,                              -- model-written summary or extraction_notes
    error_message TEXT,
    links_extracted INTEGER NOT NULL DEFAULT 0,
    links_stored INTEGER NOT NULL DEFAULT 0,
    rejected_link_types TEXT[] NOT NULL DEFAULT '{}',
    facts_needs_review INTEGER NOT NULL DEFAULT 0,
    payload_enc BYTEA,                         -- one JSON payload, encrypted under the tenant's data key
    FOREIGN KEY (tenant_id, source_id) REFERENCES source_document(tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patient(tenant_id, id) ON DELETE CASCADE
);

CREATE INDEX idx_extraction_log_source ON extraction_log(tenant_id, source_id, started_at DESC);
CREATE INDEX idx_extraction_log_status ON extraction_log(status, started_at DESC);

ALTER TABLE extraction_log ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON extraction_log
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);

GRANT SELECT, INSERT ON extraction_log TO noemr_app;
