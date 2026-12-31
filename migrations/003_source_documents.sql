-- Raw inputs that facts come from: images, PDFs, audio, text, FHIR bundles, and
-- structured entries written through the API or by agents.

CREATE TABLE source_document (
    id UUID PRIMARY KEY,                       -- equals the object storage key
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    patient_id UUID,
    channel_type TEXT NOT NULL,                -- opaque source label ('api' for uploads)
    channel_message_id TEXT NOT NULL,          -- the source's own ID for this input; makes ingest idempotent
    document_type TEXT NOT NULL DEFAULT 'unknown' CHECK (document_type IN (
        'prescription_image', 'clinical_note', 'lab_pdf', 'voice_note', 'user_text', 'fhir_bundle',
        'api_entry', 'agent_entry', 'unknown')),
    mime_type TEXT NOT NULL,
    size_bytes BIGINT NOT NULL CHECK (size_bytes >= 0),
    storage_uri TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    processing_status TEXT NOT NULL DEFAULT 'pending' CHECK (processing_status IN (
        'pending', 'processing', 'completed', 'failed')),
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    -- The processor claims a document by moving it to 'processing' and stamping the time;
    -- a claim older than the lease (a crashed worker) can be taken over
    processing_started_at TIMESTAMPTZ,
    UNIQUE (tenant_id, channel_type, channel_message_id),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patient(tenant_id, id) ON DELETE CASCADE
);

CREATE INDEX idx_source_document_patient ON source_document(tenant_id, patient_id, received_at DESC);
CREATE INDEX idx_source_document_status ON source_document(processing_status) WHERE processing_status <> 'completed';

ALTER TABLE source_document ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON source_document
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);

GRANT SELECT, INSERT, UPDATE ON source_document TO noemr_app;
