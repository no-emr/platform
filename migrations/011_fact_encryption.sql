-- Encrypting facts, step 1 of 3 (docs/security/ENCRYPTION.md, design.md §9.2).
--
-- The original wording (raw_name) and details (data) move into ciphertext sealed
-- under the record's data key, bound to the fact ID. The current-state views
-- grouped by text inside them, so the grouping name is stored as a blind index
-- (group_key, under the record's index key) and a medication's end date gets its
-- own column. Tags, dates and numbers stay searchable.
--
-- 011 adds the columns and lets `migrate encrypt-backfill` fill them for facts
-- written before it. Reads switch to the new columns next; 012 drops raw_name and data.

ALTER TABLE patient_fact
    ADD COLUMN raw_name_enc BYTEA,
    ADD COLUMN data_enc BYTEA,
    ADD COLUMN group_key TEXT,
    ADD COLUMN end_date DATE;

ALTER TABLE patient_fact ALTER COLUMN raw_name DROP NOT NULL;
ALTER TABLE patient_fact ALTER COLUMN data DROP NOT NULL;
ALTER TABLE patient_fact ADD CONSTRAINT patient_fact_wording_check
    CHECK (raw_name IS NOT NULL OR raw_name_enc IS NOT NULL);
ALTER TABLE patient_fact ADD CONSTRAINT patient_fact_details_check
    CHECK (data IS NOT NULL OR data_enc IS NOT NULL);

COMMENT ON COLUMN patient_fact.raw_name_enc IS 'raw_name sealed by the vault, purpose patient_fact, record <fact_id>:raw_name';
COMMENT ON COLUMN patient_fact.data_enc IS 'data (JSON) sealed by the vault, purpose patient_fact, record <fact_id>:data';
COMMENT ON COLUMN patient_fact.group_key IS 'Blind index of the name a current-state view groups by (drug, condition, allergen)';
COMMENT ON COLUMN patient_fact.end_date IS 'A medication''s stated end date, when it is a valid date';

CREATE INDEX idx_patient_fact_group ON patient_fact(tenant_id, patient_id, fact_type, group_key, ts DESC)
    WHERE group_key IS NOT NULL;

-- Facts stay append-only. The one update allowed fills the new columns of a
-- fact written before them, once, and changes nothing else.
CREATE OR REPLACE FUNCTION reject_patient_fact_update()
RETURNS TRIGGER AS $$
DECLARE
    added CONSTANT TEXT[] := ARRAY['raw_name_enc', 'data_enc', 'group_key', 'end_date'];
BEGIN
    IF OLD.raw_name_enc IS NULL AND OLD.data_enc IS NULL AND OLD.group_key IS NULL AND OLD.end_date IS NULL
       AND NEW.raw_name_enc IS NOT NULL AND NEW.data_enc IS NOT NULL
       AND (to_jsonb(NEW) - added) = (to_jsonb(OLD) - added) THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'patient_fact is append-only; insert a superseding fact instead (fact_id %)', OLD.fact_id;
END;
$$ LANGUAGE plpgsql;

-- The views group on group_key; facts not yet backfilled fall back to the clear text
DROP VIEW v_allergies, v_active_conditions, v_current_medications, v_effective_facts;

CREATE VIEW v_effective_facts AS
SELECT f.*
FROM patient_fact f
WHERE f.tenant_id = current_setting('app.tenant_id', true)::UUID
  AND NOT EXISTS (
      SELECT 1 FROM patient_fact s
      WHERE s.supersedes_fact_id = f.fact_id
        AND s.tenant_id = f.tenant_id
  );

CREATE VIEW v_current_medications AS
SELECT * FROM (
    SELECT DISTINCT ON (tenant_id, patient_id, coalesce(group_key, lower(coalesce(data->>'drug_name_inn', data->>'drug_name_raw', raw_name))))
        *
    FROM v_effective_facts
    WHERE fact_type = 'FACT_MEDICATION' AND subject = 'patient'
    ORDER BY tenant_id, patient_id, coalesce(group_key, lower(coalesce(data->>'drug_name_inn', data->>'drug_name_raw', raw_name))), ts DESC, created_at DESC
) latest
WHERE assertion = 'present' AND clinical_status IN ('active', 'unknown')
  AND coalesce(end_date, safe_date(data->>'end_date'), 'infinity'::DATE) >= CURRENT_DATE;

CREATE VIEW v_active_conditions AS
SELECT * FROM (
    SELECT DISTINCT ON (tenant_id, patient_id, coalesce(group_key, lower(coalesce(data->>'condition_raw', raw_name))))
        *
    FROM v_effective_facts
    WHERE fact_type = 'FACT_CONDITION' AND subject = 'patient'
    ORDER BY tenant_id, patient_id, coalesce(group_key, lower(coalesce(data->>'condition_raw', raw_name))), ts DESC, created_at DESC
) latest
WHERE assertion = 'present' AND clinical_status IN ('active', 'unknown');

CREATE VIEW v_allergies AS
SELECT * FROM (
    SELECT DISTINCT ON (tenant_id, patient_id, coalesce(group_key, lower(coalesce(data->>'allergen', raw_name))))
        *
    FROM v_effective_facts
    WHERE fact_type = 'FACT_ALLERGY' AND subject = 'patient'
    ORDER BY tenant_id, patient_id, coalesce(group_key, lower(coalesce(data->>'allergen', raw_name))), ts DESC, created_at DESC
) latest
WHERE assertion = 'present' AND clinical_status IN ('active', 'unknown');

GRANT SELECT ON v_effective_facts, v_current_medications, v_active_conditions, v_allergies TO noemr_app;
