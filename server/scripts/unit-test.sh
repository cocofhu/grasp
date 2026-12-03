#!/usr/bin/env bash
# Warm the CGO SQLite build before running the server tests. TEST_TIMEOUT sets
# the per-package test timeout and defaults to 20m for slow hosts.
set -euo pipefail
cd "$(dirname "$0")/.."
export CGO_ENABLED="${CGO_ENABLED:-1}"
export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
export GOSUMDB="${GOSUMDB:-sum.golang.google.cn}"

echo "==> warm CGO sqlite (database package)"
go test -c -o /tmp/approving-database.test ./internal/database/

TIMEOUT="${TEST_TIMEOUT:-20m}"
echo "==> go test ./... -count=1 -timeout ${TIMEOUT}"
go test ./... -count=1 -timeout "${TIMEOUT}" "$@"
