#!/usr/bin/env bash
# Deploys the platform to AWS ECS Fargate: the first time, and every release
# after it.
#
#   cp terraform.tfvars.example terraform.tfvars   # region, hosts, sign-in
#   ./deploy.sh
#
# 1. creates the image repositories and the secrets (first run)
# 2. fills the secrets that are empty: a new operator token, printed once
#    (only its SHA-256 is stored), and the model API key, asked for
# 3. builds the five images for linux/arm64 and pushes them
# 4. applies everything; Terraform runs the database setup and migrations
#    before the services change
#
# Needs terraform, docker (with buildx), the aws CLI signed in (aws sso login
# or any credentials with rights to create these resources) and openssl.
# NOEMR_IMAGE_TAG overrides the tag (default: the git commit).
# NOEMR_AUTO_APPROVE=1 applies without asking.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"
cd "$here"

die() { printf 'error: %s\n' "$*" >&2; exit 1; }
log() { printf '==> %s\n' "$*"; }
for c in terraform docker aws openssl; do command -v "$c" >/dev/null || die "$c not found"; done
[ -f terraform.tfvars ] || die "copy terraform.tfvars.example to terraform.tfvars and set the hosts"

tfvar() { sed -n "s/^$1 *= *\"\(.*\)\".*/\1/p" terraform.tfvars | head -1; }
region="$(tfvar region)"; region="${region:-us-east-1}"
name="$(tfvar name)"; name="${name:-noemr}"
export AWS_REGION="$region"
account="$(aws sts get-caller-identity --query Account --output text)" || die "sign in to AWS first"

tag="${NOEMR_IMAGE_TAG:-$(git -C "$root" rev-parse --short=12 HEAD)}"
if [ -z "${NOEMR_IMAGE_TAG:-}" ] && [ -n "$(git -C "$root" status --porcelain)" ]; then
  tag="$tag-dev$(date -u +%Y%m%d%H%M%S)" # uncommitted changes: never reuse a commit's tag
fi
export TF_VAR_image_tag="$tag"
approve=""
[ "${NOEMR_AUTO_APPROVE:-}" = 1 ] && approve=-auto-approve

terraform init -input=false >/dev/null

log "image repositories and secrets"
terraform apply $approve \
  -target=aws_ecr_repository.images \
  -target=aws_secretsmanager_secret.admin_tokens \
  -target=aws_secretsmanager_secret.model_api_key

has_value() {
  [ "$(aws secretsmanager list-secret-version-ids --secret-id "$1" --query 'length(Versions)' --output text)" != 0 ]
}
put_value() { aws secretsmanager put-secret-value --secret-id "$1" --secret-string "file:///dev/stdin" >/dev/null; }

if ! has_value "$name/admin-tokens"; then
  token="$(openssl rand -hex 32)"
  printf '%s' "$token" | openssl dgst -sha256 -r | cut -d' ' -f1 | tr -d '\n' | put_value "$name/admin-tokens"
  echo "Operator token (shown once; store it in your password manager): $token"
  unset token
fi
if ! has_value "$name/model-api-key"; then
  read -r -s -p "Model API key: " key; echo
  [ -n "$key" ] || die "the processor needs a model API key"
  printf '%s' "$key" | put_value "$name/model-api-key"
  unset key
fi

registry="$account.dkr.ecr.$region.amazonaws.com"
log "images $registry/$name/platform-*:$tag"
aws ecr get-login-password | docker login --username AWS --password-stdin "$registry" >/dev/null
for s in api mcp-server processor dispatcher migrate; do
  docker buildx build --platform linux/arm64 -t "$registry/$name/platform-$s:$tag" -f "$root/cmd/$s/Dockerfile" --push "$root"
done

log "deploy $tag"
terraform apply $approve
terraform output
