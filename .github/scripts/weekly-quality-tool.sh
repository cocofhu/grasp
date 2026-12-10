#!/usr/bin/env bash
# Install pinned weekly-report tools in the same cache as the other CI tools.
set -euo pipefail

tool="${1:?usage: weekly-quality-tool.sh gremlins|jscpd|dupl [arguments...]}"
shift
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cache="${XDG_CACHE_HOME:-$HOME/.cache}/grasp-ci"
mkdir -p "$cache"

case "$tool" in
  gremlins) version=0.8.0 ;;
  jscpd) version=5.4.3 ;;
  dupl) version=1.1.0 ;;
  *) echo "unknown weekly tool: ${tool}" >&2; exit 64 ;;
esac
bin="${cache}/${tool}-${version}"

if [[ ! -x "$bin" ]]; then
  tmp="$(mktemp -d "${cache}/${tool}.XXXXXX")"
  trap 'rm -rf "$tmp"' EXIT

  if [[ "$tool" == dupl ]]; then
    GOBIN="$tmp" GOPROXY="${GOPROXY:-https://proxy.golang.org|direct}" \
      go install "github.com/mibk/dupl@v${version}"
  else
    platform="$(uname -s)-$(uname -m)"
    case "${tool}:${platform}" in
      gremlins:Linux-x86_64 | gremlins:Linux-amd64)
        url="https://github.com/go-gremlins/gremlins/releases/download/v${version}/gremlins_${version}_linux_amd64.tar.gz"
        sum="9308a3f2523a19ce6938ddd12912b61f8cc45c4ef39e9d9f7560032968518de0"
        ;;
      gremlins:Linux-aarch64 | gremlins:Linux-arm64)
        url="https://github.com/go-gremlins/gremlins/releases/download/v${version}/gremlins_${version}_linux_arm64.tar.gz"
        sum="d4c8b27519b68d32a2d21f439affe4950756b529c3a63b57a0e6d48312d7a5a4"
        ;;
      jscpd:Linux-x86_64 | jscpd:Linux-amd64)
        url="https://github.com/kucherenko/jscpd/releases/download/v${version}/jscpd-linux-x64-gnu.tar.gz"
        sum="a19d719331b21a047a7537f982566dabcf6d6e5f51581c3b80d9c420979cc92c"
        ;;
      jscpd:Linux-aarch64 | jscpd:Linux-arm64)
        url="https://github.com/kucherenko/jscpd/releases/download/v${version}/jscpd-linux-arm64-gnu.tar.gz"
        sum="221a62a254ab4cc42f26e076943ca79ecd311ae41646a76a08e4b790ed8c5fbe"
        ;;
      *) echo "${tool}: unsupported platform ${platform}" >&2; exit 1 ;;
    esac
    "${root}/.github/scripts/retry-network.sh" curl -fsSL --connect-timeout 15 --max-time 60 \
      "$url" -o "${tmp}/archive.tgz"
    if ! printf '%s  %s\n' "$sum" "${tmp}/archive.tgz" | sha256sum --check --status; then
      echo "${tool} ${version}: SHA-256 verification failed on ${platform}" >&2
      exit 1
    fi
    tar -xzf "${tmp}/archive.tgz" -C "$tmp" "$tool"
  fi

  install -m 755 "${tmp}/${tool}" "${tmp}/bin"
  mv "${tmp}/bin" "$bin"
fi

"$bin" "$@"
