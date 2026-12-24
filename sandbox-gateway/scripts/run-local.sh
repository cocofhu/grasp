#!/usr/bin/env bash
# 本机无鉴权启动 gateway（不依赖 compose 镜像拉取；直连宿主机 Docker）
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT/gateway"
BIN="${ROOT}/bin/sandbox-gateway"
mkdir -p "$ROOT/bin"
if [[ ! -x "$BIN" ]] || [[ "$ROOT/gateway" -nt "$BIN" ]]; then
  echo "building $BIN ..."
  CGO_ENABLED=0 go build -ldflags="-s -w" -o "$BIN" ./cmd/server
fi
export SBGW_CONFIG="${SBGW_CONFIG:-$ROOT/deploy/config/config.local.yaml}"
# Use the development PostgreSQL instance or an explicitly supplied DSN.
if [[ -z "${SBGW_DB_DSN:-}" && -f "$ROOT/../.devdata/postgres.env" && -z "${PGPASSWORD:-}" ]]; then
  export SBGW_DB_DSN="postgresql://grasp_gateway@127.0.0.1:${GRASP_LOCAL_POSTGRES_PORT:-15432}/grasp_gateway?sslmode=disable"
  PGPASSWORD=$(sed -n 's/^GRASP_PG_RUNNER_PASSWORD=//p' "$ROOT/../.devdata/postgres.env")
  export PGPASSWORD
fi
echo "config=$SBGW_CONFIG"
exec "$BIN" -config "$SBGW_CONFIG"
