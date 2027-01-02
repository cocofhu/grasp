#!/usr/bin/env bash
# Server coverage gate: core unit-testable packages
# (identity/authcore and HTTP / agentcapabilities / config / crypto / textutil / logging / models / shutdown / router / mcp / turnqueue).
# Excludes handlers/services/sandbox/runtime/database/browser/cmd
# (integration/IO surfaces covered via go test ./... and e2e subsets).
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
MIN="${1:-90}"
cd "$ROOT"
COVER="$(mktemp)"; trap 'rm -f "$COVER"' EXIT
PKGS=(
  ./kernel/...
  ./plugins/identity/accounts/httpapi
  ./plugins/identity/accounts/internal/authcore
  ./plugins/agent/api/grants
  ./cmd/grasp/config
  ./plugins/agent/credentials/api/crypto
  ./plugins/identity/audit/api/redact
  ./plugins/http/internal/version
  ./cmd/grasp/logging
  ./plugins/agent/api/tool
  ./plugins/agent/api/agenterr
  ./plugins/conversation/records/api/message
  ./plugins/usage/api/tokens
  ./plugins/mcp/api/preview
  ./plugins/code-hosting/api/gitref
  ./plugins/storage/blob
  ./plugins/storage/sqlutil
  ./plugins/http/download
  ./plugins/{agent,desktop-browser,identity,sandbox,ssh-gateway,storage}/settings
  ./plugins/preview/settings
  ./plugins/http/router
  ./plugins/mcp/host/...
  ./plugins/mcp/api
  ./plugins/{conversation,agent-loop,artifact,reference}/tools
  ./plugins/conversation/queue
)
LIST="$(go list "${PKGS[@]}" | paste -sd, -)"
./scripts/with-test-postgres.sh go test "${PKGS[@]}" -count=1 -timeout 20m -coverpkg="$LIST" -coverprofile="$COVER"
TOTAL="$(go tool cover -func="$COVER" | awk '/^total:/{gsub(/%/,"",$NF); print $NF}')"
if [[ -z "${TOTAL}" ]]; then
  echo "FAIL: unable to parse total coverage from go tool cover" >&2
  exit 1
fi
echo "server-core coverage=${TOTAL}% (min=${MIN}%)"
# Export for CI badge publishing (does not affect the gate below).
if [[ -n "${GITHUB_OUTPUT:-}" ]]; then
  echo "coverage_pct=${TOTAL}" >>"$GITHUB_OUTPUT"
fi
if [[ -n "${COVER_CHECK_OUT:-}" ]]; then
  printf '%s\n' "$TOTAL" >"$COVER_CHECK_OUT"
fi
awk -v t="$TOTAL" -v m="$MIN" 'BEGIN{ if ((t+0)<(m+0)) { print "FAIL"; exit 1 } print "OK" }'
