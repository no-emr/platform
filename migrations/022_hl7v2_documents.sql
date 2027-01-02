-- HL7 v2 messages are a document type, read by code like FHIR bundles
ALTER TABLE source_document DROP CONSTRAINT source_document_document_type_check;
ALTER TABLE source_document ADD CONSTRAINT source_document_document_type_check CHECK (document_type IN (
    'prescription_image', 'clinical_note', 'lab_pdf', 'voice_note', 'user_text', 'fhir_bundle', 'hl7v2',
    'api_entry', 'agent_entry', 'unknown'));
