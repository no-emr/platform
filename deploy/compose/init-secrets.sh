#!/usr/bin/env bash
# Writes ./secrets for deploy/compose, once. Back up vault_local_kek apart
# from the database: without it, encrypted data cannot be read.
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
if [ ! -s secrets/database_url ]; then
  read -r -p "DATABASE_URL (postgres://user:password@host:5432/db?sslmode=verify-full): " url
  write database_url "$url"
fi
if [ ! -s secrets/claude_api_key ]; then
  read -r -s -p "Model API key (empty to set later): " key; echo
  write claude_api_key "$key"
fi
echo "Keep ./secrets out of version control and back up vault_local_kek."
