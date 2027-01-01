-- Encrypting link rationale, step 2 of 2: drop the clear rationale column.
--
-- Refuses to run while any link still has a clear rationale: run
-- `go run ./cmd/migrate encrypt-backfill` (it needs the vault key), then
-- `migrate up` again. This migration deletes the clear copies for good.

DO $$
DECLARE
    remaining BIGINT;
BEGIN
    SELECT COUNT(*) INTO remaining FROM fact_link WHERE rationale IS NOT NULL;
    IF remaining > 0 THEN
        RAISE EXCEPTION '% link rationales are not encrypted yet: run "migrate encrypt-backfill", then "migrate up" again', remaining;
    END IF;
END
$$;

DROP VIEW v_effective_links;
ALTER TABLE fact_link DROP COLUMN rationale;

-- Strictly append-only again: the backfill is done
CREATE OR REPLACE FUNCTION reject_fact_link_update()
RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'fact_link is append-only; insert a retraction row instead (link_id %)', OLD.link_id;
END;
$$ LANGUAGE plpgsql;

CREATE VIEW v_effective_links AS
SELECT DISTINCT ON (tenant_id, source_fact_id, target_fact_id, link_type) *
FROM (
    SELECT l.link_id, l.tenant_id, l.patient_id,
           effective_fact_id(l.source_fact_id) AS source_fact_id,
           effective_fact_id(l.target_fact_id) AS target_fact_id,
           l.link_type, l.rationale_enc, l.confidence, l.origin, l.source_id, l.created_at, l.recorded_by
    FROM fact_link l
    WHERE l.tenant_id = current_setting('app.tenant_id', true)::UUID
      AND l.retracts_link_id IS NULL
      AND NOT EXISTS (SELECT 1 FROM fact_link r WHERE r.retracts_link_id = l.link_id)
) resolved
WHERE source_fact_id <> target_fact_id
ORDER BY tenant_id, source_fact_id, target_fact_id, link_type, confidence DESC, created_at DESC;

GRANT SELECT ON v_effective_links TO noemr_app;
