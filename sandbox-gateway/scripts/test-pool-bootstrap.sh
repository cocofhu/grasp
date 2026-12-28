#!/usr/bin/env bash
# Requires Linux network namespaces and a private PostgreSQL Unix socket.
set -euo pipefail
: "${TEST_POSTGRES_DSN:?Set the test PostgreSQL URI with host=/path/to/socket-directory}"
root="$(cd "$(dirname "$0")/../.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
cd "$root"
export TEST_BOOT_GATEWAY_BINARY="$tmp/gateway.test"
export TEST_BOOT_SCRIPT="$root/sandbox-gateway/sandbox/scripts/grasp-bootstrap.sh"
export TEST_BOOT_LEVEL="$root/sandbox-gateway/sandbox/IMAGE_LEVEL"
export TEST_BOOT_RUNTIME="$tmp/runtime.tgz"
PYTHONPATH=sandbox-gateway/scripts python3 -B -c 'from test_bootstrap_batch import runtime; import sys; sys.stdout.buffer.write(runtime())' >"$TEST_BOOT_RUNTIME"
(cd sandbox-gateway/gateway && go test -c -ldflags="-s -w" -o "$TEST_BOOT_GATEWAY_BINARY" ./internal/service)
go test -count=1 -ldflags="-s -w" -v -run '^TestPoolBootstrapAfterPublisherExit$' ./plugins/sandbox/gateway
