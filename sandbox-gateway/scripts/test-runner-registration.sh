#!/usr/bin/env bash
# Linux only. Run with disposable PostgreSQL and Redis on private Unix sockets.
set -euo pipefail
: "${TEST_POSTGRES_DSN:?Set a private PostgreSQL URI with host=/path/to/socket-directory}"
: "${TEST_REDIS_URL:?Set a private Redis Unix URL for the isolated network namespace}"
cd "$(dirname "$0")/../.."
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
export TEST_SERVER_BINARY="$tmp/server.test"
export TEST_RUNNER_BINARY="$tmp/runner.test"
go test -c -o "$TEST_SERVER_BINARY" ./cmd/grasp
go test -C sandbox-gateway/sandbox -c -o "$TEST_RUNNER_BINARY" ./internal/daemon
go test -C sandbox-gateway/gateway -c -o "$tmp/gateway.test" ./internal/api
export TEST_SSHD_BINARY="$tmp/sshd"
CGO_ENABLED=0 go build -o "$TEST_SSHD_BINARY" ./sandbox-gateway/scripts/testdata/sshd.go
export TEST_EDITOR_BINARY="$tmp/code-server"
CGO_ENABLED=0 go build -o "$TEST_EDITOR_BINARY" ./sandbox-gateway/scripts/testdata/editor
export TEST_OUTER_NETNS
TEST_OUTER_NETNS="$(readlink /proc/self/ns/net)"
for test in TestIsolatedPoolRegistration TestIsolatedReplicaForward TestIsolatedSSHReplicaHandoff TestIsolatedInteractiveHandoff; do
  unshare --net bash -ec 'ip link set lo up; exec "$1" -test.v -test.timeout=75s -test.run="^$2$"' runner "$tmp/gateway.test" "$test"
done
