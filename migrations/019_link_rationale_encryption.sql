-- Encrypting link rationale, step 1 of 2 (docs/security/ENCRYPTION.md).
--
-- A link's rationale is a short reason in the source's or model's words, so it
-- can hold clinical wording. It moves into ciphertext sealed under the record's
-- data key (purpose patient_fact, record <link_id>:rationale), like a fact's
-- wording. Link type, endpoints and confidence stay queryable.
--
-- 019 adds the column and lets `migrate encrypt-backfill` seal links written
-- before it; 020 drops the clear column.

ALTER TABLE fact_link ADD COLUMN rationale_enc BYTEA;

COMMENT ON COLUMN fact_link.rationale_enc IS 'rationale sealed by the vault, purpose patient_fact, record <link_id>:rationale';

-- Links stay append-only. The one update allowed moves a clear rationale into
-- rationale_enc, once, and changes nothing else.
CREATE OR REPLACE FUNCTION reject_fact_link_update()
RETURNS TRIGGER AS $$
DECLARE
    moved CONSTANT TEXT[] := ARRAY['rationale', 'rationale_enc'];
BEGIN
    IF OLD.rationale IS NOT NULL AND OLD.rationale_enc IS NULL
       AND NEW.rationale IS NULL AND NEW.rationale_enc IS NOT NULL
       AND (to_jsonb(NEW) - moved) = (to_jsonb(OLD) - moved) THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'fact_link is append-only; insert a retraction row instead (link_id %)', OLD.link_id;
END;
$$ LANGUAGE plpgsql;

-- The effective links carry the ciphertext too (appended, so the view keeps its columns)
CREATE OR REPLACE VIEW v_effective_links AS
SELECT DISTINCT ON (tenant_id, source_fact_id, target_fact_id, link_type) *
FROM (
    SELECT l.link_id, l.tenant_id, l.patient_id,
           effective_fact_id(l.source_fact_id) AS source_fact_id,
           effective_fact_id(l.target_fact_id) AS target_fact_id,
           l.link_type, l.rationale, l.confidence, l.origin, l.source_id, l.created_at, l.recorded_by,
           l.rationale_enc
    FROM fact_link l
    WHERE l.tenant_id = current_setting('app.tenant_id', true)::UUID
      AND l.retracts_link_id IS NULL
      AND NOT EXISTS (SELECT 1 FROM fact_link r WHERE r.retracts_link_id = l.link_id)
) resolved
WHERE source_fact_id <> target_fact_id
ORDER BY tenant_id, source_fact_id, target_fact_id, link_type, confidence DESC, created_at DESC;
