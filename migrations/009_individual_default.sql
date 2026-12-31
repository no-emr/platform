-- A record created without a type is a personal record: one person, the owner
-- (docs/design.md, section 3.1). Existing tenants keep their type.
ALTER TABLE tenants ALTER COLUMN org_type SET DEFAULT 'individual';
