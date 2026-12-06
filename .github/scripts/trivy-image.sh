#!/usr/bin/env bash
# Scan the CI-built Docker image with a pinned Trivy release.
set -euo pipefail

VERSION="0.77.0"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"

if [[ $# -ne 2 ]]; then
  echo "usage: trivy-image.sh server|sandbox report.json" >&2
  exit 64
fi

target="$1"
report="$2"
case "$target" in
  server) image="grasp-server:ci" ;;
  sandbox) image="universal-sandbox:ci" ;;
  *)
    echo "trivy: unknown image target ${target}" >&2
    exit 64
    ;;
esac

cache="${XDG_CACHE_HOME:-$HOME/.cache}/grasp-ci"
mkdir -p "$cache"
bin="${cache}/trivy-${VERSION}"

if [[ ! -x "$bin" ]]; then
  platform="$(uname -s)-$(uname -m)"
  case "$platform" in
    Linux-x86_64 | Linux-amd64)
      asset="Linux-64bit"
      digest="c9504e6ff8184b91e8e7266c84ad8538f76347f1e5488e07cb083855883cd9a6"
      ;;
    Linux-aarch64 | Linux-arm64)
      asset="Linux-ARM64"
      digest="fd74c0251b136a68532f1cdbe38c3a52c2da1b4f11b0b81f643babfbc36ca595"
      ;;
    Darwin-x86_64 | Darwin-amd64)
      asset="macOS-64bit"
      digest="80418b41b3371b2013a28d438f6051e0d430ba6619a71efb4bcb423b367fdfd7"
      ;;
    Darwin-aarch64 | Darwin-arm64)
      asset="macOS-ARM64"
      digest="83a0ed9b360e31c07b9bdfed3dadea01136f83fbe3b7f6f57112b2aa033783c5"
      ;;
    *)
      echo "trivy: unsupported platform ${platform}" >&2
      exit 1
      ;;
  esac
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT
  url="https://github.com/aquasecurity/trivy/releases/download/v${VERSION}/trivy_${VERSION}_${asset}.tar.gz"
  archive="${tmp}/trivy.tar.gz"
  "${ROOT}/.github/scripts/retry-network.sh" curl -fsSL --connect-timeout 15 --max-time 60 \
    "$url" -o "$archive"
  printf '%s  %s\n' "$digest" "$archive" | shasum -a 256 --check
  tar -xzf "$archive" -C "$tmp" trivy
  install -m 755 "${tmp}/trivy" "$bin"
fi

"$bin" image --image-src docker --scanners vuln --severity CRITICAL \
  --ignorefile "${ROOT}/.github/trivy-${target}-ignore.yaml" \
  --format json --list-all-pkgs=false --show-suppressed --no-progress --output "$report" \
  --timeout 15m "$image"

# Trivy's --ignore-unfixed filters advisory statuses. The gate requires
# an actual fixed version on a finding that survived the image's ignore file.
count="$(jq -e '
  if (.SchemaVersion | type) != "number" or ((.Results // []) | type) != "array" then
    error("invalid Trivy report")
  else
    [(.Results // [])[] | (.Vulnerabilities // [])[]
     | select(.Severity == "CRITICAL" and ((.FixedVersion // "") | test("\\S")))]
    | length
  end
' "$report")"
printf '%s: %s CRITICAL findings with available fixes\n' "$image" "$count"
((count == 0))
