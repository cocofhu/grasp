#!/usr/bin/env bash
# Pin govulncheck, then apply govulncheck-allowlist.json.
# Local command matches the govulncheck job in .github/workflows/security.yml.
# Does not read Actions secrets.
set -euo pipefail

VERSION="v1.1.4"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

cache="${XDG_CACHE_HOME:-$HOME/.cache}/grasp-ci"
mkdir -p "$cache"
# Use the same patched Go release for standard-library analysis and CI builds.
# Local runs need Go >= 1.26.12 and < 1.27. Cache the scanner per toolchain.
go_ver="$(go env GOVERSION)"
bin="${cache}/govulncheck-${VERSION}-${go_ver}"

if [[ ! -x "$bin" ]]; then
  GOBIN="$cache" GOPROXY="${GOPROXY:-https://proxy.golang.org,direct}" \
    go install "golang.org/x/vuln/cmd/govulncheck@${VERSION}"
  mv "${cache}/govulncheck" "$bin"
fi

GOVULNCHECK_BIN="$bin" node "${ROOT}/.github/scripts/govulncheck-check.mjs"
