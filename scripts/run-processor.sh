#!/usr/bin/env bash
# Run the processor with the local dev settings (scripts/dev-up.sh writes .dev/current)
set -euo pipefail
cd "$(dirname "$0")/.."
if [ -f .dev/current ]; then
  # shellcheck disable=SC1091
  source .dev/current
else
  echo "warning: .dev/current not found; run scripts/dev-up.sh first" >&2
fi
SERVICE_NAME=processor exec go run ./cmd/processor
