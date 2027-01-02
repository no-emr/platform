#!/usr/bin/env bash
# Deploys the platform to Google Cloud Run: the first time, and every
# release after it.
#
#   cp terraform.tfvars.example terraform.tfvars   # project, region, sign-in
#   ./deploy.sh
#
# 1. creates the image registry and the secrets (first run)
# 2. fills the secrets that are empty: a new operator token, printed once
#    (only its SHA-256 is stored), and the model API key, asked for
# 3. builds the five images for linux/amd64 and pushes them
# 4. applies everything; Terraform runs the database setup and migrations
#    before the services change
#
# Needs terraform, docker (with buildx), gcloud signed in
# (gcloud auth login && gcloud auth application-default login) and openssl.
# NOEMR_IMAGE_TAG overrides the tag (default: the git commit).
# NOEMR_AUTO_APPROVE=1 applies without asking.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"
cd "$here"

die() { printf 'error: %s\n' "$*" >&2; exit 1; }
log() { printf '==> %s\n' "$*"; }
for c in terraform docker gcloud openssl; do command -v "$c" >/dev/null || die "$c not found"; done
[ -f terraform.tfvars ] || die "copy terraform.tfvars.example to terraform.tfvars and set project_id"

tfvar() { sed -n "s/^$1 *= *\"\(.*\)\".*/\1/p" terraform.tfvars | head -1; }
project="$(tfvar project_id)"
region="$(tfvar region)"; region="${region:-us-central1}"
name="$(tfvar name)"; name="${name:-noemr}"
[ -n "$project" ] || die "set project_id in terraform.tfvars"

tag="${NOEMR_IMAGE_TAG:-$(git -C "$root" rev-parse --short=12 HEAD)}"
if [ -z "${NOEMR_IMAGE_TAG:-}" ] && [ -n "$(git -C "$root" status --porcelain)" ]; then
  tag="$tag-dev$(date -u +%Y%m%d%H%M%S)" # uncommitted changes: never reuse a commit's tag
fi
export TF_VAR_image_tag="$tag"
approve=""
[ "${NOEMR_AUTO_APPROVE:-}" = 1 ] && approve=-auto-approve

terraform init -input=false >/dev/null

log "registry and secrets"
terraform apply $approve \
  -target=google_artifact_registry_repository.images \
  -target=google_secret_manager_secret.admin_tokens \
  -target=google_secret_manager_secret.model_api_key

has_version() {
  [ -n "$(gcloud secrets versions list "$1" --project "$project" --filter=state=enabled --limit=1 --format='value(name)')" ]
}
add_version() { gcloud secrets versions add "$1" --project "$project" --data-file=- >/dev/null; }

if ! has_version "$name-admin-tokens"; then
  token="$(openssl rand -hex 32)"
  printf '%s' "$token" | openssl dgst -sha256 -r | cut -d' ' -f1 | tr -d '\n' | add_version "$name-admin-tokens"
  echo "Operator token (shown once; store it in your password manager): $token"
  unset token
fi
if ! has_version "$name-model-api-key"; then
  read -r -s -p "Model API key: " key; echo
  [ -n "$key" ] || die "the processor needs a model API key"
  printf '%s' "$key" | add_version "$name-model-api-key"
  unset key
fi

registry="$region-docker.pkg.dev/$project/$name"
log "images $registry/platform-*:$tag"
gcloud auth configure-docker "$region-docker.pkg.dev" --quiet >/dev/null 2>&1
for s in api mcp-server processor dispatcher migrate; do
  docker buildx build --platform linux/amd64 -t "$registry/platform-$s:$tag" -f "$root/cmd/$s/Dockerfile" --push "$root"
done

log "deploy $tag"
terraform apply $approve
terraform output
