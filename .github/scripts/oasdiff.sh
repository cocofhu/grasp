#!/usr/bin/env bash
# Check the versioned OpenAPI contract on a pull request's merge candidate.
set -euo pipefail

VERSION="1.42.0"
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
legacy_spec="server/openapi.yaml"
sources="server/openapi"

if [[ $# -ne 2 ]]; then
  echo "usage: oasdiff.sh BASE_COMMIT CANDIDATE_COMMIT" >&2
  exit 64
fi

base="$(git rev-parse --verify --end-of-options "$1^{commit}")"
candidate="$(git rev-parse --verify --end-of-options "$2^{commit}")"

indent() {
  awk '{ if (length($0)) print "  " $0; else print "" }'
}

# Read both historical layouts and the current per-plugin contract.
# Always prefer the plugin layout so a stale legacy file cannot mask changes.
bundle_at() {
  local commit="$1" out="$2" file
  if git cat-file -e "${commit}:plugins/http/openapi/document.yaml" 2>/dev/null; then
    python3 -I "${script_dir}/oasdiff-plugins.py" "$commit" > "$out"
    return
  fi
  if git cat-file -e "${commit}:${legacy_spec}" 2>/dev/null; then
    git cat-file blob "${commit}:${legacy_spec}" > "$out"
    return
  fi
  git cat-file blob "${commit}:${sources}/document.yaml" > "$out"
  printf 'paths:\n' >> "$out"
  while IFS= read -r file; do
    [[ "$file" == *.yaml ]] && git cat-file blob "${commit}:${file}" | indent >> "$out"
  done < <(git ls-tree --name-only "$commit" -- "${sources}/paths/" | LC_ALL=C sort)
  printf 'components:\n' >> "$out"
  git cat-file blob "${commit}:${sources}/components.yaml" | indent >> "$out"
}

bundles="$(mktemp -d)"
trap 'rm -r -- "$bundles"' EXIT
bundle_at "$base" "${bundles}/base.yaml"
bundle_at "$candidate" "${bundles}/candidate.yaml"

summarize() {
  local message="$1"
  local report="${2:-}"
  printf 'oasdiff: %s\n' "$message"
  if [[ -n "${GITHUB_STEP_SUMMARY:-}" ]]; then
    {
      printf '\n### OpenAPI compatibility (oasdiff %s)\n\n%s\n\n' "$VERSION" "$message"
      if [[ -n "$report" ]]; then
        cat "$report"
      fi
    } >> "$GITHUB_STEP_SUMMARY"
  elif [[ -n "$report" ]]; then
    cat "$report"
  fi
}

if cmp -s "${bundles}/base.yaml" "${bundles}/candidate.yaml"; then
  summarize "OpenAPI is unchanged."
  exit 0
fi

cache="${XDG_CACHE_HOME:-$HOME/.cache}/grasp-ci"
mkdir -p "$cache"
bin="${cache}/oasdiff-${VERSION}"
tmp="$(mktemp -d "${cache}/oasdiff-work.XXXXXX")"
trap 'rm -r -- "$tmp" "$bundles"' EXIT

if [[ ! -x "$bin" ]]; then
  platform="$(uname -s)-$(uname -m)"
  case "$platform" in
    Linux-x86_64 | Linux-amd64)
      asset="linux_amd64"
      digest="38e86350eac8a1cb6e0dfe2e87b0fee04ebb44f552e2db693ce7284cbaed9462"
      ;;
    Linux-aarch64 | Linux-arm64)
      asset="linux_arm64"
      digest="6a61b7ae41de86fd9b2dcf3ef082ac8394fc1a34e26e6ad9f047578f944d0987"
      ;;
    Darwin-x86_64 | Darwin-amd64 | Darwin-aarch64 | Darwin-arm64)
      asset="darwin_all"
      digest="3c07a587a766a391bbf13cae77458ae41d139280f226ea9df02ec49138e644f8"
      ;;
    *)
      echo "oasdiff: unsupported platform ${platform}" >&2
      exit 1
      ;;
  esac
  archive="${tmp}/oasdiff.tar.gz"
  url="https://github.com/oasdiff/oasdiff/releases/download/v${VERSION}/oasdiff_${VERSION}_${asset}.tar.gz"
  bash "${script_dir}/retry-network.sh" curl -fsSL --connect-timeout 15 --max-time 60 "$url" -o "$archive"
  printf '%s  %s\n' "$digest" "$archive" | shasum -a 256 --check
  tar -xzf "$archive" -C "$tmp" oasdiff
  install -m 755 "${tmp}/oasdiff" "${tmp}/oasdiff-install"
  mv -f -- "${tmp}/oasdiff-install" "$bin"
fi

cp "${bundles}/base.yaml" "${tmp}/base.yaml"
cp "${bundles}/candidate.yaml" "${tmp}/candidate.yaml"
printf '{}\n' > "${tmp}/config.yaml"
report="${tmp}/report.md"

status=0
"$bin" --config "${tmp}/config.yaml" breaking "${tmp}/base.yaml" "${tmp}/candidate.yaml" \
  --allow-external-refs=false --fail-on WARN --format markdown > "$report" || status=$?

case "$status" in
  0)
    summarize "No breaking API changes." "$report"
    ;;
  1)
    if [[ ! -s "$report" ]]; then
      summarize "Comparison failed (exit 1) without an oasdiff report."
      exit "$status"
    fi
    if [[ "${OASDIFF_ARCH_EXCEPTION:-false}" == "true" ]]; then
      summarize "Breaking API changes allowed by the arch-exception label." "$report"
    else
      summarize "Breaking API changes detected." "$report"
      exit "$status"
    fi
    ;;
  *)
    summarize "Comparison failed (exit ${status}). See the job log for the tool error."
    exit "$status"
    ;;
esac

# The fixed-method comparison omits OpenAPI 3.0 additional operations.
"$bin" flatten "${tmp}/base.yaml" --allow-external-refs=false --format json > "${tmp}/base.json"
"$bin" flatten "${tmp}/candidate.yaml" --allow-external-refs=false --format json > "${tmp}/candidate.json"
connect_flags=()
if [[ "${OASDIFF_ARCH_EXCEPTION:-false}" == "true" ]]; then
  connect_flags+=(--allow-removal)
fi
python3 -I "${script_dir}/oasdiff-connect.py" ${connect_flags[@]+"${connect_flags[@]}"} "${tmp}/base.json" "${tmp}/candidate.json" "${tmp}/connect.json"
if [[ -s "${tmp}/connect.json" ]]; then
  "$bin" validate "${tmp}/connect.json" --allow-external-refs=false
fi
