#!/usr/bin/env bash
# Writes ./secrets for deploy/compose, once. Back up vault_local_kek apart
# from the database: without it, encrypted data cannot be read.
#   ./init-secrets.sh             # an external database: asks for DATABASE_URL
#   ./init-secrets.sh --with-db   # the bundled PostgreSQL (COMPOSE_PROFILES=db)
set -euo pipefail
cd "$(dirname "$0")"
# The directory keeps other users of this host out; the files stay readable
# so the services (uid 1000 in the containers) can read the mounted copies
mkdir -p secrets && chmod 700 secrets
umask 022
write() { [ -s "secrets/$1" ] && { echo "secrets/$1 exists; kept"; return; }; printf '%s' "$2" > "secrets/$1"; echo "wrote secrets/$1"; }

write vault_local_kek "$(openssl rand -base64 32)"
# The services keep only the token's SHA-256; the token is printed once
if [ ! -s secrets/admin_tokens ]; then
  token="$(openssl rand -hex 32)"
  write admin_tokens "$(printf '%s' "$token" | openssl dgst -sha256 -r | cut -d' ' -f1)"
  echo "Operator token (shown once; store it in your password manager): $token"
fi
# --with-db: PostgreSQL runs on this host (COMPOSE_PROFILES=db); otherwise
# the URL of yours is asked for
write db_password "$(openssl rand -hex 24)"
if [ "${1:-}" = "--with-db" ]; then
  # The database is on the Compose network only, never published
  write database_url "postgres://noemr:$(cat secrets/db_password)@db:5432/noemr?sslmode=disable"
  grep -qs '^COMPOSE_PROFILES=db' .env || echo "Set COMPOSE_PROFILES=db in .env to run the database here"
elif [ ! -s secrets/database_url ]; then
  read -r -p "DATABASE_URL (postgres://user:password@host:5432/db?sslmode=verify-full): " url
  write database_url "$url"
fi
if [ ! -s secrets/claude_api_key ]; then
  read -r -s -p "Model API key (empty to set later): " key; echo
  write claude_api_key "$key"
fi
echo "Keep ./secrets out of version control and back up vault_local_kek."
