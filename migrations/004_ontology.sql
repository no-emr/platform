-- Canonical ontology: global reference data (no tenant, no RLS), seeded from
-- ontology/tags.json by cmd/migrate.

CREATE TABLE canonical_tag (
    tag_id TEXT PRIMARY KEY,
    axis TEXT NOT NULL,
    category TEXT,
    display_name TEXT NOT NULL,
    definition TEXT,
    parent_tags TEXT[] NOT NULL DEFAULT '{}',
    synonyms TEXT[] NOT NULL DEFAULT '{}',
    examples TEXT[] NOT NULL DEFAULT '{}',
    associated_organs TEXT[] NOT NULL DEFAULT '{}',
    attributes JSONB NOT NULL DEFAULT '{}'::jsonb,
    deprecated BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE INDEX idx_canonical_tag_axis ON canonical_tag(axis);
CREATE INDEX idx_canonical_tag_parents ON canonical_tag USING gin(parent_tags);

CREATE TABLE canonical_tag_relation (
    id BIGSERIAL PRIMARY KEY,
    source_tag TEXT NOT NULL REFERENCES canonical_tag(tag_id),
    target_tag TEXT NOT NULL REFERENCES canonical_tag(tag_id),
    relation_type TEXT NOT NULL,
    severity TEXT,
    description TEXT,
    evidence_level TEXT,
    UNIQUE (source_tag, target_tag, relation_type)
);

CREATE INDEX idx_canonical_tag_relation_target ON canonical_tag_relation(target_tag);

-- Mappings to free code systems (WHO ATC, WHO ICD-11, LOINC). Codes stay optional
-- on facts; this table maps outward on demand (exports, reporting).
CREATE TABLE canonical_tag_code (
    tag_id TEXT NOT NULL REFERENCES canonical_tag(tag_id),
    code_system TEXT NOT NULL CHECK (code_system IN ('atc', 'icd11', 'loinc')),
    code TEXT NOT NULL,
    display TEXT NOT NULL DEFAULT '',
    -- exact: the tag and the code mean the same thing; broader: the code covers more than the tag
    match TEXT NOT NULL DEFAULT 'exact' CHECK (match IN ('exact', 'broader')),
    -- false until checked against the publisher's browser (WHO ATC/DDD index, ICD-11 browser, LOINC search)
    verified BOOLEAN NOT NULL DEFAULT FALSE,
    ontology_version TEXT NOT NULL,
    PRIMARY KEY (tag_id, code_system, code)
);

CREATE INDEX idx_canonical_tag_code_code ON canonical_tag_code(code_system, code);

CREATE TABLE ontology_version (
    version TEXT PRIMARY KEY,
    source_sha256 TEXT NOT NULL,
    deployed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    is_current BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE UNIQUE INDEX idx_ontology_version_current ON ontology_version(is_current) WHERE is_current;

GRANT SELECT ON canonical_tag, canonical_tag_relation, canonical_tag_code, ontology_version TO noemr_app;
