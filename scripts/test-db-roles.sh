#!/usr/bin/env bash
# Runs the integration tests on PostgreSQL 16 over TLS, signed in as a role
# set up by deploy/sql/service-role.sql: not a superuser, no CREATEROLE, not
# the database's owner. An RDS or Cloud SQL IAM user is in the same position.
# Needs Docker and psql-free: psql runs inside the container.
set -euo pipefail
cd "$(dirname "$0")/.."
name=noemr-test-pg16
port=${NOEMR_TEST_PG_PORT:-15433}
docker rm -f "$name" >/dev/null 2>&1 || true
trap 'docker rm -f "$name" >/dev/null 2>&1 || true' EXIT

docker run -d --name "$name" -p "127.0.0.1:$port:5432" -e POSTGRES_PASSWORD=admin -e POSTGRES_DB=noemr \
  postgres:16 -c ssl=on \
  -c ssl_cert_file=/etc/ssl/certs/ssl-cert-snakeoil.pem -c ssl_key_file=/etc/ssl/private/ssl-cert-snakeoil.key >/dev/null
for _ in $(seq 60); do
  docker exec "$name" pg_isready -U postgres -d noemr >/dev/null 2>&1 && break
  sleep 1
done
sleep 1

# The service role, as an IAM user would be: LOGIN and nothing else
docker exec "$name" psql -q -U postgres -d noemr -c "CREATE ROLE noemr_service LOGIN PASSWORD 'service'"
docker exec -i "$name" psql -q -U postgres -d noemr -v service_role=noemr_service -f - < deploy/sql/service-role.sql
# Running it again changes nothing
docker exec -i "$name" psql -q -U postgres -d noemr -v service_role=noemr_service -f - < deploy/sql/service-role.sql

export NOEMR_TEST_DATABASE_URL="postgres://noemr_service:service@127.0.0.1:$port/noemr?sslmode=require"
export NOEMR_TEST_BUS=${NOEMR_TEST_BUS:-postgres}
go test -count=1 -tags=integration -p 1 ./pkg/db/ ./tests/integration/... "$@"
