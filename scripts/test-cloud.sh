#!/usr/bin/env bash
# Runs the storage and key-service tests against local emulators: LocalStack
# (S3 and KMS) and fake-gcs-server (Cloud Storage). Google Cloud KMS has no
# emulator; its wrapper is tested against a fake in pkg/vault.
#
#   scripts/test-cloud.sh            start the emulators, test, stop them
#   NOEMR_TEST_DATABASE_URL=...      also runs the vault integration test
set -euo pipefail
cd "$(dirname "$0")/.."

LOCALSTACK_PORT=${LOCALSTACK_PORT:-14566}
GCS_PORT=${GCS_PORT:-14443}
BUCKET=noemr-test-bucket

cleanup() { docker rm -f noemr-test-localstack noemr-test-gcs >/dev/null 2>&1 || true; }
trap cleanup EXIT
cleanup
docker run -d --name noemr-test-localstack -p "$LOCALSTACK_PORT:4566" -e SERVICES=kms,s3 localstack/localstack:3 >/dev/null
docker run -d --name noemr-test-gcs -p "$GCS_PORT:4443" fsouza/fake-gcs-server:1 -scheme http -port 4443 -public-host "localhost:$GCS_PORT" >/dev/null

for _ in $(seq 60); do
  curl -sf "http://localhost:$LOCALSTACK_PORT/_localstack/health" | grep -q '"kms": "\(available\|running\)"' &&
    curl -sf "http://localhost:$GCS_PORT/storage/v1/b" >/dev/null && break
  sleep 2
done
curl -sf -X PUT "http://localhost:$LOCALSTACK_PORT/$BUCKET" >/dev/null
curl -sf -X POST -H 'Content-Type: application/json' --data "{\"name\":\"$BUCKET\"}" "http://localhost:$GCS_PORT/storage/v1/b" >/dev/null

export AWS_ACCESS_KEY_ID=test AWS_SECRET_ACCESS_KEY=test AWS_REGION=us-east-1
export NOEMR_TEST_S3_ENDPOINT="http://localhost:$LOCALSTACK_PORT" NOEMR_TEST_S3_BUCKET=$BUCKET
export NOEMR_TEST_AWS_KMS_ENDPOINT="http://localhost:$LOCALSTACK_PORT"
export STORAGE_EMULATOR_HOST="localhost:$GCS_PORT" NOEMR_TEST_GCS_BUCKET=$BUCKET

go test -count=1 -run 'Conforms|LocalStack|KMS|Router' -v ./pkg/storage/ ./pkg/vault/ | grep -E '^(--- |ok|FAIL|panic)'
if [ -n "${NOEMR_TEST_DATABASE_URL:-}" ]; then
  go test -tags=integration -count=1 -run 'TestTenantMovesToAWSKMS' -v ./tests/integration/ | grep -E '^(--- |ok|FAIL|panic)'
fi
