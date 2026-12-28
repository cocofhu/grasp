#!/usr/bin/env bash
# Local Docker Gateway. Match the pool ID, credential and HTTP origin on Server.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT/gateway"
BIN="${ROOT}/bin/sandbox-gateway"
mkdir -p "$ROOT/bin"
export SBGW_CONTROL_ADDR="${SBGW_CONTROL_ADDR:-127.0.0.1:8090}"
export SBGW_BOOTSTRAP_ADDR="${SBGW_BOOTSTRAP_ADDR:-:8091}"
export SBGW_BOOTSTRAP_URL="${SBGW_BOOTSTRAP_URL:-http://host.docker.internal:8091}"
export SBGW_BOOTSTRAP_SOURCE="${SBGW_BOOTSTRAP_SOURCE:-http://127.0.0.1:8092}"
export SBGW_POOL_ID="${SBGW_POOL_ID:-local}"
export SBGW_RUNNER_ADDR="${SBGW_RUNNER_ADDR:-:18443}"
: "${SBGW_REDIS_URL:?Set the private Redis URL for Runner routes}"
: "${SBGW_RUNNER_URL:?Set wss://pool-host/runner reachable by sandbox Runners}"
CGO_ENABLED=0 go build -ldflags="-s -w" -o "$BIN" ./cmd/server
export SBGW_CONFIG="${SBGW_CONFIG:-$ROOT/deploy/config/config.local.yaml}"
# Use the development PostgreSQL instance or an explicitly supplied DSN.
if [[ -z "${SBGW_DB_DSN:-}" && -f "$ROOT/../.devdata/postgres.env" && -z "${PGPASSWORD:-}" ]]; then
  export SBGW_DB_DSN="postgresql://grasp_gateway@127.0.0.1:${GRASP_LOCAL_POSTGRES_PORT:-15432}/grasp_gateway?sslmode=disable"
  PGPASSWORD=$(sed -n 's/^GRASP_PG_GATEWAY_PASSWORD=//p' "$ROOT/../.devdata/postgres.env")
  export PGPASSWORD
fi
echo "config=$SBGW_CONFIG"
exec "$BIN" -config "$SBGW_CONFIG"
