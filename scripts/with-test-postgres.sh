#!/usr/bin/env bash
# Run a test command against an existing test service or a private short-lived one.
set -euo pipefail

if (( $# == 0 )); then
  echo "Usage: $0 COMMAND [ARG...]" >&2
  exit 2
fi
if [[ -n "${TEST_POSTGRES_DSN:-}" ]]; then
  exec "$@"
fi
if ! command -v docker >/dev/null; then
  echo "Set TEST_POSTGRES_DSN to a dedicated PostgreSQL test database or install Docker." >&2
  exit 1
fi

image=postgres:16
if ! docker image inspect "$image" >/dev/null 2>&1; then
  root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
  "$root/.github/scripts/retry-network.sh" docker pull "$image" >&2
fi
password=$(openssl rand -hex 16)
container=$(POSTGRES_PASSWORD="$password" docker run --pull=never --rm -d -p 127.0.0.1::5432 \
  -e POSTGRES_USER=grasp_test -e POSTGRES_PASSWORD -e POSTGRES_DB=postgres "$image")
trap 'docker rm -f "$container" >/dev/null' EXIT
port=$(docker port "$container" 5432/tcp)
for ((attempt=0; attempt<60; attempt++)); do
  if docker exec "$container" pg_isready -q -h 127.0.0.1 -U grasp_test -d postgres; then
    export TEST_POSTGRES_DSN="postgres://grasp_test:${password}@${port}/postgres?sslmode=disable"
    "$@"
    exit 0
  fi
  sleep 1
done
echo "Timed out starting the test PostgreSQL service" >&2
exit 1
