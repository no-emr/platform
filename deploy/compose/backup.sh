#!/bin/sh
# Runs in the backup container (COMPOSE_PROFILES=db): a compressed dump of
# the bundled database every BACKUP_INTERVAL_HOURS, kept BACKUP_KEEP_DAYS, in
# ./backups. A dump holds the database; the vault key is not in it. Keep
# both, in different places. Restore (with the services stopped):
#   docker compose stop api mcp-server processor dispatcher
#   docker compose cp backups/noemr-<time>.dump db:/tmp/restore.dump
#   docker compose exec db pg_restore -U noemr -d noemr --clean --if-exists /tmp/restore.dump
set -eu
PGPASSWORD="$(cat /run/secrets/db_password)"
export PGPASSWORD
interval=$(( ${BACKUP_INTERVAL_HOURS:-24} * 3600 ))
keep=${BACKUP_KEEP_DAYS:-14}

until pg_isready -q; do sleep 2; done
while true; do
  f="/backups/noemr-$(date -u +%Y%m%dT%H%M%SZ).dump"
  if pg_dump --format=custom --compress=9 --file="$f.partial"; then
    mv "$f.partial" "$f"
    echo "backup: wrote $f"
  else
    echo "backup: pg_dump failed" >&2
  fi
  # Old dumps and failed partial files past the retention
  find /backups -maxdepth 1 -name 'noemr-*.dump*' -mtime +"$keep" -delete
  sleep "$interval"
done
