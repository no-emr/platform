-- Encrypting facts, step 3 of 3: drop the clear raw_name and data columns.
--
-- Refuses to run while any fact is still in clear: run
-- `go run ./cmd/migrate encrypt-backfill` (it needs the vault key), then
-- `migrate up` again. This migration deletes the clear copies for good.

DO $$
DECLARE
    remaining BIGINT;
BEGIN
    SELECT COUNT(*) INTO remaining FROM patient_fact WHERE raw_name_enc IS NULL OR data_enc IS NULL;
    IF remaining > 0 THEN
        RAISE EXCEPTION '% facts are not encrypted yet: run "migrate encrypt-backfill", then "migrate up" again', remaining;
    END IF;
END
$$;

DROP VIEW v_allergies, v_active_conditions, v_current_medications, v_effective_facts;

DROP INDEX idx_patient_fact_data;
ALTER TABLE patient_fact DROP CONSTRAINT patient_fact_wording_check;
ALTER TABLE patient_fact DROP CONSTRAINT patient_fact_details_check;
ALTER TABLE patient_fact DROP COLUMN raw_name;
ALTER TABLE patient_fact DROP COLUMN data;
ALTER TABLE patient_fact ALTER COLUMN raw_name_enc SET NOT NULL;
ALTER TABLE patient_fact ALTER COLUMN data_enc SET NOT NULL;

-- Strictly append-only again: the backfill is done
CREATE OR REPLACE FUNCTION reject_patient_fact_update()
RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'patient_fact is append-only; insert a superseding fact instead (fact_id %)', OLD.fact_id;
END;
$$ LANGUAGE plpgsql;

CREATE VIEW v_effective_facts AS
SELECT f.*
FROM patient_fact f
WHERE f.tenant_id = current_setting('app.tenant_id', true)::UUID
  AND NOT EXISTS (
      SELECT 1 FROM patient_fact s
      WHERE s.supersedes_fact_id = f.fact_id
        AND s.tenant_id = f.tenant_id
  );

-- Current state groups on the blind index of the name; facts without one
-- (a nameless medication) each stand alone
CREATE VIEW v_current_medications AS
SELECT * FROM (
    SELECT DISTINCT ON (tenant_id, patient_id, coalesce(group_key, fact_id::text))
        *
    FROM v_effective_facts
    WHERE fact_type = 'FACT_MEDICATION' AND subject = 'patient'
    ORDER BY tenant_id, patient_id, coalesce(group_key, fact_id::text), ts DESC, created_at DESC
) latest
WHERE assertion = 'present' AND clinical_status IN ('active', 'unknown')
  AND coalesce(end_date, 'infinity'::DATE) >= CURRENT_DATE;

CREATE VIEW v_active_conditions AS
SELECT * FROM (
    SELECT DISTINCT ON (tenant_id, patient_id, coalesce(group_key, fact_id::text))
        *
    FROM v_effective_facts
    WHERE fact_type = 'FACT_CONDITION' AND subject = 'patient'
    ORDER BY tenant_id, patient_id, coalesce(group_key, fact_id::text), ts DESC, created_at DESC
) latest
WHERE assertion = 'present' AND clinical_status IN ('active', 'unknown');

CREATE VIEW v_allergies AS
SELECT * FROM (
    SELECT DISTINCT ON (tenant_id, patient_id, coalesce(group_key, fact_id::text))
        *
    FROM v_effective_facts
    WHERE fact_type = 'FACT_ALLERGY' AND subject = 'patient'
    ORDER BY tenant_id, patient_id, coalesce(group_key, fact_id::text), ts DESC, created_at DESC
) latest
WHERE assertion = 'present' AND clinical_status IN ('active', 'unknown');

GRANT SELECT ON v_effective_facts, v_current_medications, v_active_conditions, v_allergies TO noemr_app;
