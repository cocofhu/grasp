#!/usr/bin/env bash
# Run the local checks that CI would run for the trees this branch changes.
#
#   scripts/check.sh              checks for files changed since the merge base
#   scripts/check.sh --all        every check, regardless of changes
#   scripts/check.sh --full       also run full test suites (go test ./..., vitest)
#   scripts/check.sh --base REF   compare with REF (default origin/release/modules, then origin/main)
#
# Server tests use TEST_POSTGRES_DSN or a disposable Docker service.
# A missing tool is reported as SKIP, never as PASS.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT" || exit 1

base=""
all=0
full=0

usage() {
  sed -n '2,10p' "$0" | sed 's/^# \{0,1\}//'
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --all) all=1 ;;
    --full) full=1 ;;
    --base)
      shift
      base="${1:-}"
      ;;
    -h | --help)
      usage
      exit 0
      ;;
    *)
      echo "check.sh: unknown option $1" >&2
      usage >&2
      exit 2
      ;;
  esac
  shift
done

if [[ -z "$base" ]]; then
  for candidate in origin/release/modules origin/main; do
    if git rev-parse --verify --quiet "$candidate" >/dev/null; then
      base="$candidate"
      break
    fi
  done
fi

changed=()
if [[ "$all" -eq 0 ]]; then
  if [[ -z "$base" ]] || ! merge_base="$(git merge-base "$base" HEAD 2>/dev/null)"; then
    echo "check.sh: no base branch found; running every check (use --base REF)." >&2
    all=1
  else
    while IFS= read -r path; do
      changed+=("$path")
    done < <(
      {
        git diff --name-only "$merge_base"
        git ls-files --others --exclude-standard
      } | sort -u
    )
  fi
fi

# touched PATTERN... succeeds when --all is set or a changed path matches a pattern.
touched() {
  [[ "$all" -eq 1 ]] && return 0
  local path pattern
  for path in ${changed[@]+"${changed[@]}"}; do
    for pattern in "$@"; do
      # shellcheck disable=SC2053 # Glob matching against the pattern is intended.
      [[ "$path" == $pattern ]] && return 0
    done
  done
  return 1
}

logs="$(mktemp -d)"
trap 'rm -rf "$logs"' EXIT
results=()
log_count=0
failed=0

# run NAME DIR COMMAND... runs a check in DIR and records PASS or FAIL.
run() {
  local name="$1" dir="$2"
  shift 2
  local log="$logs/$log_count.log"
  log_count=$((log_count + 1))
  printf '%-52s' "$name"
  if (cd "$ROOT/$dir" && "$@") >"$log" 2>&1; then
    echo "PASS"
    results+=("PASS  $name")
  else
    echo "FAIL"
    results+=("FAIL  $name")
    failed=1
    echo "----- $name (cd $dir && $*) -----"
    tail -n 40 "$log"
    echo "-----"
  fi
}

# skip NAME REASON records a check that could not run.
skip() {
  printf '%-52s%s\n' "$1" "SKIP ($2)"
  results+=("SKIP  $1: $2")
}

have() { command -v "$1" >/dev/null 2>&1; }

# no_output COMMAND... fails and prints the output when COMMAND lists any file.
# shellcheck disable=SC2329 # Invoked through run.
no_output() {
  local out
  out="$("$@")" || return 1
  [[ -z "$out" ]] && return 0
  echo "files to fix ($*):"
  echo "$out"
  return 1
}

# Checks for a Go module directory.
go_module() {
  local dir="$1" label="$2"
  if ! have go; then
    skip "$label: Go checks" "install Go 1.26.12"
    return
  fi
  run "$label: gofmt" "$dir" no_output gofmt -l .
  run "$label: goimports" "$dir" no_output go run golang.org/x/tools/cmd/goimports@v0.49.0 -l .
  run "$label: go mod tidy" "$dir" go mod tidy -diff
  run "$label: go vet" "$dir" go vet ./...
  if have golangci-lint; then
    run "$label: golangci-lint" "$dir" golangci-lint run --config "$ROOT/.golangci.yml" ./...
  else
    skip "$label: golangci-lint" "install v2.12: go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.12.0"
  fi
}

echo "Base: ${base:-none}$([[ "$all" -eq 1 ]] && echo ' (all checks)')"
echo

# Always-on gate (.github/workflows/ci.yml).
if have node; then
  run "gate: brand text" . node scripts/assert-no-approving-brand.mjs
else
  skip "gate: brand text" "install Node 24"
fi
if touched '.github/*' '*.sh' 'scripts/*' 'sandbox-gateway/*'; then
  run "gate: actionlint" . ./.github/scripts/actionlint.sh
  run "gate: shellcheck (error)" . ./.github/scripts/shellcheck-error.sh
fi
if touched '.github/*'; then
  for test in test-ci-plan test-ci-tool-downloads test-publish-pages test-code-health test-pr-policy test-arch-metrics test-oasdiff test-complexity-ratchet test-module-coverage; do
    run "gate: $test.py" . python3 ".github/scripts/$test.py"
  done
fi

# Server (ci-server, ci.yml go-hygiene and gate).
if touched 'deploy/grasp/*' 'scripts/*' 'docs/reference/CONFIGURATION.md' 'plugins/*' 'go.*' 'architecture.json' 'cmd/*' 'internal/*' 'kernel/*' 'profiles/*' '.golangci*.yml'; then
  go_module . server
  if have go; then
    if have golangci-lint && [[ -n "$base" ]]; then
      run "server: complexity of changed code" . ./.github/scripts/complexity-ratchet.sh "$base"
    elif ! have golangci-lint; then
      skip "server: complexity of changed code" "needs golangci-lint"
    fi
    run "server: gen-configdoc -check" . go run ./cmd/gen-configdoc -out docs/reference/CONFIGURATION.md -check
    run "server: gen-codingtools -check" . go run ./cmd/gen-codingtools -check
    run "server: gen-errcodes -check" . go run ./cmd/gen-errcodes -check
    run "server: gen-plugins -check" . go run ./cmd/gen-plugins -check
    run "server: architecture guards" . ./scripts/with-test-postgres.sh go test -count=1 ./internal/archguard ./internal/enumguard ./internal/i18nguard ./internal/docguard ./plugins/http/router ./kernel/errors ./cmd/gen-errcodes
    # The restart suite lives behind the e2ereal tag. Exercise its local
    # contracts separately without launching the full Docker stack.
    if touched 'internal/e2e/*'; then
      run "server: restart contracts" . ./scripts/with-test-postgres.sh go test -tags=e2ereal -run '^TestRestartReattach(ComposeReadsOnlyStdout|OnboardingContract)$' ./internal/e2e
    fi
    if [[ "$full" -eq 1 ]]; then
      run "server: go test ./... (PostgreSQL)" . ./scripts/with-test-postgres.sh go test ./...
    else
      go_pkgs=()
      while IFS= read -r pkg; do
        go_pkgs+=("$pkg")
      done < <(
        for path in ${changed[@]+"${changed[@]}"}; do
          [[ "$path" =~ ^(internal|cmd|kernel|plugins)/.*\.go$ ]] || continue
          [[ "$path" != internal/e2e/* ]] || continue
          # A removed package can still have a directory on disk. Keep a
          # package in scope when only some of its Go files were deleted.
          dir=$(dirname "$path")
          compgen -G "$dir/*.go" >/dev/null || continue
          echo "./$(dirname "$path")"
        done | sort -u
      )
      if [[ -n "${go_pkgs[0]:-}" ]]; then
        run "server: go test (changed packages)" . ./scripts/with-test-postgres.sh go test "${go_pkgs[@]}"
      else
        skip "server: go test" "no changed server packages; use --full for go test ./..."
      fi
    fi
  fi
fi

# Web (ci-web).
if touched 'web/*' 'plugins/*/web/*' 'plugins/tsconfig.json' 'plugins/agent/codingtools/*' 'plugins/page-harness/assets/*' \
    'plugins/*/openapi/*' 'cmd/gen-openapi/*' 'internal/openapi/*' 'plugins/*/locales/*' 'plugins/*/errors.yaml' \
    'kernel/errors/*' 'plugins/*/plugin.yaml' 'profiles/*' 'plugins/agent/modelconfig/api/toolpolicy/*'; then
  if ! have npm; then
    skip "web: checks" "install Node 24"
  elif [[ ! -d web/node_modules ]]; then
    skip "web: checks" "run (cd web && npm ci) first"
  else
    run "web: check:openapi" web npm run check:openapi
    run "web: lint" web npm run lint
    run "web: vue-tsc" web npx vue-tsc --noEmit
    if [[ "$full" -eq 1 ]]; then
      run "web: unit tests" web npm test
    elif [[ -n "$base" ]]; then
      if touched 'plugins/*/locales/*' 'plugins/*/errors.yaml' 'kernel/errors/*'; then
        run "web: plugin translations" web npx vitest run src/locales src/plugins/api/transport/httpCore.errors.test.ts
      fi
      run "web: unit tests (changed)" web npx vitest run --changed "$base" --passWithNoTests
    fi
  fi
fi

# Docs (ci-docs).
if touched 'docs/*' 'plugins/agent/web/assets/provider-logos/*' 'web/public/fonts/*'; then
  if ! have npm; then
    skip "docs: build" "install Node 24"
  elif [[ ! -d docs/node_modules ]]; then
    skip "docs: build" "run (cd docs && npm ci) first"
  else
    run "docs: build" docs npm run build
  fi
fi

# Gateway and sandbox Go modules (ci-gateway, ci-sandbox).
if touched 'sandbox-gateway/gateway/*'; then
  go_module sandbox-gateway/gateway gateway
fi
if touched 'sandbox-gateway/sandbox/*'; then
  go_module sandbox-gateway/sandbox sandbox
fi

echo
echo "Summary"
printf '  %s\n' "${results[@]}"
echo
echo "CI only: MySQL and multi-service checks, coverage gates, -race,"
echo "Playwright, Agent E2E, sandbox images, and checks that need secrets."

exit "$failed"
