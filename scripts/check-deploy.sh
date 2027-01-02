#!/usr/bin/env bash
# Checks deploy/: the Cloud Run and ECS Terraform is formatted and valid, the
# ECS Terraform plans against LocalStack (no AWS account), and the
# production Compose file and Caddyfile parse, with and without the bundled
# database. Needs Docker; uses a local terraform when installed.
set -euo pipefail
cd "$(dirname "$0")/.."
root="$PWD"
out="$(mktemp -d)"
trap 'rm -rf "$out"; docker rm -f noemr-check-localstack >/dev/null 2>&1 || true' EXIT

TERRAFORM_IMAGE=hashicorp/terraform:1.9

# terraform <module> <args>: a local terraform, else the image
terraform() {
  local m="$1"; shift
  if type -P terraform >/dev/null; then (cd "$out/deploy/$m" && command terraform "$@")
  else docker run --rm -v "$out/deploy:/deploy" -w "/deploy/$m" "$TERRAFORM_IMAGE" "$@"; fi
}

# A copy, so the check leaves no .terraform in the working tree
mkdir -p "$out/deploy"
cp -R deploy/cloudrun deploy/ecs deploy/sql "$out/deploy/"
for m in cloudrun ecs; do
  echo "== $m"
  rm -rf "$out/deploy/$m/.terraform" "$out/deploy/$m/.terraform.lock.hcl"
  terraform "$m" fmt -check -recursive
  terraform "$m" init -backend=false -input=false >/dev/null
  terraform "$m" validate
  bash -n "deploy/$m/deploy.sh"
done
bash -n deploy/ecs/run-task.sh

echo "== ecs plan (LocalStack)"
# A plan reads only the account, the zones and IAM, which LocalStack answers
port=${LOCALSTACK_PORT:-14568}
docker run -d --name noemr-check-localstack -p "$port:4566" -e SERVICES=sts,ec2,iam localstack/localstack:3 >/dev/null
for _ in $(seq 60); do
  curl -sf "http://localhost:$port/_localstack/health" | grep -q '"ec2": "\(available\|running\)"' && break
  sleep 2
done
host=localhost
type -P terraform >/dev/null || host=host.docker.internal
cat > "$out/deploy/ecs/zz_localstack_override.tf" <<TF
provider "aws" {
  access_key                  = "test"
  secret_key                  = "test"
  skip_credentials_validation = true
  skip_metadata_api_check     = true
  skip_requesting_account_id  = true
  endpoints {
    sts = "http://$host:$port"
    ec2 = "http://$host:$port"
    iam = "http://$host:$port"
  }
}
TF
plan() {
  if type -P terraform >/dev/null; then (cd "$out/deploy/ecs" && command terraform plan -input=false -lock=false -no-color "$@" >/dev/null)
  else docker run --rm --add-host=host.docker.internal:host-gateway -v "$out/deploy:/deploy" -w /deploy/ecs "$TERRAFORM_IMAGE" plan -input=false -lock=false -no-color "$@" >/dev/null; fi
}
vars=(-var image_tag=check -var api_host=api.example.org -var mcp_host=mcp.example.org)
plan "${vars[@]}" -var certificate_arn=arn:aws:acm:us-east-1:000000000000:certificate/check
plan "${vars[@]}" -var route53_zone_id=ZCHECK -var nat_gateway=true -var db_multi_az=true
if plan "${vars[@]}" 2>/dev/null; then echo "ecs: a plan without a certificate or zone should fail" >&2; exit 1; fi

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
