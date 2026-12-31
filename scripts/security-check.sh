#!/usr/bin/env bash
# Checks the working tree for secret files and credentials that must never be
# committed. Usage: scripts/security-check.sh (make security-check)
set -uo pipefail

cd "$(dirname "$0")/.."

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'
ISSUES=0

pass() { echo -e "${GREEN}✓${NC} $1"; }
warn() { echo -e "${YELLOW}⚠${NC} $1"; ISSUES=$((ISSUES + 1)); }
fail() { echo -e "${RED}✗${NC} $1"; ISSUES=$((ISSUES + 1)); }

# Files git would publish: tracked plus untracked-but-not-ignored
files() { git ls-files --cached --others --exclude-standard; }

echo "1. Secret files"
SECRET_FILES=$(files | grep -E '\.(env|key|pem|crt|pfx|p12|jks|keystore)$|(^|/)(credentials|.*service-account.*|.*-key)\.json$' | grep -v '\.example$' || true)
if [ -z "$SECRET_FILES" ]; then pass "no secret files"; else fail "secret files:"; echo "$SECRET_FILES" | sed 's/^/      /'; fi

echo "2. Credentials in file contents"
# Meta access tokens, Anthropic keys, private keys, generic API keys
PATTERN='EAA[A-Za-z0-9]{40,}|sk-ant-[A-Za-z0-9_-]{20,}|-----BEGIN [A-Z ]*PRIVATE KEY-----|AIza[0-9A-Za-z_-]{35}'
HITS=$(files | grep -v '^scripts/security-check.sh$' | xargs grep -nIE "$PATTERN" 2>/dev/null | cut -c1-120 || true)
if [ -z "$HITS" ]; then pass "no credentials found"; else fail "possible credentials:"; echo "$HITS" | sed 's/^/      /'; fi

echo "3. Hardcoded credentials in Go"
HARDCODED=$(files | grep '\.go$' | xargs grep -nE '(password|secret|api_key|token)\s*[:=]\s*"[^"]{8,}"' 2>/dev/null | grep -v '_test.go' | grep -v '// ' || true)
if [ -z "$HARDCODED" ]; then pass "none"; else warn "review manually:"; echo "$HARDCODED" | head -5 | sed 's/^/      /'; fi

echo "4. Local configuration is ignored"
for f in .env .dev; do
  if [ -e "$f" ] && ! git check-ignore -q "$f"; then fail "$f exists and is not ignored"; fi
done
pass ".env and .dev are ignored (or absent)"

echo "5. History"
if command -v gitleaks >/dev/null 2>&1; then
  if gitleaks detect --no-banner --redact --source=. >/dev/null 2>&1; then pass "gitleaks: history clean"; else fail "gitleaks found secrets in history (make scan-repo)"; fi
else
  warn "gitleaks not installed; history not scanned (brew install gitleaks)"
fi

echo
if [ "$ISSUES" -eq 0 ]; then
  echo -e "${GREEN}Security check passed${NC}"
else
  echo -e "${YELLOW}$ISSUES issue(s); see above${NC}"
  exit 1
fi
