#!/usr/bin/env bash
# Linux only. Run with a disposable PostgreSQL database on a Unix socket.
set -euo pipefail
: "${TEST_POSTGRES_DSN:?Set a private PostgreSQL URI with host=/path/to/socket-directory}"
cd "$(dirname "$0")/../.."
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
export TEST_SERVER_BINARY="$tmp/server.test"
export TEST_RUNNER_BINARY="$tmp/runner.test"
go test -c -o "$TEST_SERVER_BINARY" ./cmd/grasp
go test -C sandbox-gateway/sandbox -c -o "$TEST_RUNNER_BINARY" ./internal/daemon
go test -C sandbox-gateway/gateway -c -o "$tmp/gateway.test" ./internal/api
export TEST_OUTER_NETNS
TEST_OUTER_NETNS="$(readlink /proc/self/ns/net)"
unshare --net bash -ec 'ip link set lo up; exec "$1" -test.v -test.timeout=75s -test.run=^TestIsolatedPoolRegistration$' runner "$tmp/gateway.test"
