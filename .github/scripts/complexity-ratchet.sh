#!/usr/bin/env bash
# Run .golangci.new.yml on the merge base and on HEAD, then fail when HEAD adds
# or worsens a gocognit / funlen finding (see complexity_ratchet.py).
#
#   complexity-ratchet.sh BASE_REF
#
# Both runs use HEAD's configuration so a base without the file still compares.
# Needs golangci-lint on PATH and the base commit in the local clone.
set -euo pipefail

base_ref="${1:?usage: complexity-ratchet.sh BASE_REF}"
root="$(git rev-parse --show-toplevel)"
cd "$root"
merge_base="$(git merge-base "$base_ref" HEAD)"
work="$(mktemp -d)"
cleanup() {
  git worktree remove --force "$work/base" >/dev/null 2>&1 || true
  rm -rf -- "$work"
}
trap cleanup EXIT

lint() {
  local tree="$1" report="$2" status=0
  cp "$root/.golangci.new.yml" "$tree/.golangci.ratchet.yml"
  (
    cd "$tree"
    if [[ ! -f go.mod ]]; then cd server; fi
    GOLANGCI_LINT_CACHE="$work/lint-cache-${tree##*/}" \
      golangci-lint run --config "$tree/.golangci.ratchet.yml" --issues-exit-code=0 \
      --max-issues-per-linter=0 --max-same-issues=0 \
      --path-mode=abs --output.json.path="$report" ./...
  ) || status=$?
  rm -f "$tree/.golangci.ratchet.yml"
  if [[ "$status" -ne 0 ]]; then
    echo "::error::golangci-lint failed with status $status in $tree"
    return "$status"
  fi
}

git worktree add --quiet --detach "$work/base" "$merge_base"
echo "complexity-ratchet: comparing HEAD with merge base ${merge_base}"
lint "$work/base" "$work/base.json"
lint "$root" "$work/head.json"
python3 "$root/.github/scripts/complexity_ratchet.py" --repo "$root" --base "$merge_base" --head HEAD \
  --base-report "$work/base.json" --head-report "$work/head.json" \
  --base-tree "$work/base" --head-tree "$root"
