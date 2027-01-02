-- One-time setup for IAM database sign-in (DB_AUTH=aws-iam or gcp-iam).
-- Run it as the database's admin user, in the platform's database, before
-- the first migration:
--
--   psql "$ADMIN_DATABASE_URL" -v service_role=noemr_service -v rds=1 -f service-role.sql   # RDS
--   psql "$ADMIN_DATABASE_URL" -v service_role='noemr-platform@PROJECT.iam' -f service-role.sql  # Cloud SQL
--
-- service_role is the role the services and migrations sign in as. On RDS
-- this script creates it (LOGIN, with rds_iam). On Cloud SQL, Terraform
-- creates it as the IAM user named after the service account.
--
-- The service role needs no superuser, CREATEROLE or database ownership.
-- The migrations create every table, so the service role owns them. The two
-- NOLOGIN roles the platform switches to are created here, where the admin
-- can create roles, and granted to the service role.

\set ON_ERROR_STOP on

\if :{?rds}
SELECT format('CREATE ROLE %I LOGIN', :'service_role')
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'service_role') \gexec
GRANT rds_iam TO :"service_role";
\endif

SELECT format('CREATE ROLE %I NOLOGIN NOSUPERUSER NOBYPASSRLS', r)
FROM unnest(ARRAY['noemr_app', 'noemr_eraser']) AS r
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = r) \gexec

GRANT noemr_app, noemr_eraser TO :"service_role";
GRANT USAGE, CREATE ON SCHEMA public TO :"service_role";
