#!/usr/bin/env bash
# Checks deploy/: the Helm chart renders and its manifests match the
# Kubernetes schemas, the Terraform is formatted and valid, and the
# production Compose file parses. Needs Docker; uses local helm and
# terraform when installed.
set -euo pipefail
cd "$(dirname "$0")/.."
root="$PWD"
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT

HELM_IMAGE=alpine/helm:3.16.4
KUBECONFORM_IMAGE=ghcr.io/yannh/kubeconform:v0.6.7
TERRAFORM_IMAGE=hashicorp/terraform:1.9

helm() {
  if type -P helm >/dev/null; then command helm "$@"
  else docker run --rm -v "$root/deploy/helm:/charts" -w /charts "$HELM_IMAGE" "$@"; fi
}
terraform() {
  if type -P terraform >/dev/null; then command terraform "$@"
  else docker run --rm -v "$root/deploy/terraform:/tf" -w "/tf/${TF_DIR:-}" "$TERRAFORM_IMAGE" "$@"; fi
}

echo "== helm"
(cd deploy/helm && helm lint noemr -f noemr/ci/file-values.yaml)
for v in file aws gcp bundled-db; do
  (cd deploy/helm && helm template noemr noemr -f "noemr/ci/$v-values.yaml") > "$out/$v.yaml"
  docker run --rm -v "$out:/w" "$KUBECONFORM_IMAGE" -strict -summary "/w/$v.yaml"
done
# The guards refuse installs that cannot work
if (cd deploy/helm && helm template noemr noemr --set secrets.existingSecret=x --set config.STORAGE_BACKEND=s3) >/dev/null 2>&1; then
  echo "the chart accepted s3 without a bucket" >&2; exit 1
fi
if (cd deploy/helm && helm template noemr noemr -f noemr/ci/bundled-db-values.yaml --set secrets.values.database_url=x) >/dev/null 2>&1; then
  echo "the chart accepted a database_url with the bundled database" >&2; exit 1
fi

echo "== terraform"
for d in aws gcp; do
  (cd "deploy/terraform/$d" && TF_DIR=$d terraform fmt -check -recursive && TF_DIR=$d terraform init -backend=false -input=false >/dev/null && TF_DIR=$d terraform validate)
done

echo "== compose"
c="$out/compose"; mkdir -p "$c/secrets"
cp deploy/compose/docker-compose.yml deploy/compose/Caddyfile "$c/"
cp deploy/compose/env.example "$c/.env"
for s in database_url db_password vault_local_kek admin_tokens claude_api_key; do : > "$c/secrets/$s"; done
docker compose --project-directory "$c" -f "$c/docker-compose.yml" config -q
COMPOSE_PROFILES=db docker compose --project-directory "$c" -f "$c/docker-compose.yml" config -q
docker run --rm -e API_HOST=api.example.org -e MCP_HOST=mcp.example.org -v "$c/Caddyfile:/etc/caddy/Caddyfile:ro" caddy:2 caddy validate --config /etc/caddy/Caddyfile >/dev/null 2>&1
bash -n deploy/compose/init-secrets.sh
sh -n deploy/compose/backup.sh
echo "deploy: ok"
