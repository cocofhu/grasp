# AGENTS.md — repo contribution rules

**This file is the short, hard contribution / change-code rules for this
repository.** It is for humans and coding agents working on Grasp.

This file does **not** replace [`CONTRIBUTING.md`](CONTRIBUTING.md),
[`README.md`](README.md), or other encyclopedic docs. Prefer this page for
path→commands, gates, pitfalls, and do-not-touch; use CONTRIBUTING for full
setup and layout.

## Read which doc

| Need | File |
|------|------|
| Commands, gates, pitfalls, do-not-touch | This file |
| Module map, layers and allowed dependencies | [`architecture.json`](architecture.json) and `plugins/<name>/architecture.json` |
| Where new behavior goes | [Module guide](docs/content/guide/modules.md), section “新行为放哪里” |
| Add a feature-level plugin | [Built-in plugin layout and build selection](docs/dev/feature-plugins.md) |
| Which document to edit, and when to log | [`docs/agent/README.md`](docs/agent/README.md) |
| Internal development log | [`docs/dev/devlog/`](docs/dev/devlog/README.md) |
| Environment and full contribution flow | [`CONTRIBUTING.md`](CONTRIBUTING.md) |

Boundaries only — do not copy command blocks into the handbook. See
[`docs/agent/README.md`](docs/agent/README.md).

## Development log (hard rule)

When a change is worth a later reader, add **one new file**
`docs/dev/devlog/YYYY-MM/YYYY-MM-DD-<slug>.md` (template and naming in
[`docs/dev/devlog/README.md`](docs/dev/devlog/README.md)): date, scope (paths),
what, why, how verified. Do not edit other entries, and do not paste that
journal into this file.

If the change has **no** user-visible behavior, do **not** edit
[`CHANGELOG.md`](CHANGELOG.md). If it does, still write the DEVLOG entry and
add a separate `Unreleased` bullet in `CHANGELOG.md`.

---

## Directory roles

| Path | Role |
|------|------|
| `cmd/` | Service composition in `cmd/grasp`, generators, and diagnostics |
| `kernel/` | Standard-library plugin registry, lifecycle, scope, settings helpers, error contract and internationalization |
| `profiles/` | Build selections for full, development, headless, and minimal products |
| `plugins/<name>/` | Plugin entry point, manifest, architecture, README, server implementation, and optional Web contributions |
| `internal/` | Build manifests, guards and test helpers. The server dependency graph must exclude the root `internal/` tree |
| `deploy/grasp/` | Service images and sample config. Restart tests live in `internal/e2e/` |
| `web/` | Vue 3 application and dependencies for `plugins/*/web/` |
| `sandbox-gateway/gateway/` | Gateway control plane |
| `sandbox-gateway/sandbox/` | Sandbox image (environment + `grasp-bootstrap.sh` only) and the runtime bundle source (`scripts/`, `cmd/`, `internal/`, `web/`) |
| `sandbox-gateway/scripts/` | Sandbox smoke / E2E scripts, cover helpers |
| `scripts/build-sandbox-runtime.sh` | Builds the sandbox runtime bundle (also run by `deploy/grasp/Dockerfile`) |
| `docs/` | Project site (static HTML) + help (Markdown → HTML); CI publishes to `cocofhu/approving-pages` |

Always-on branch-protection job: `.github/workflows/ci.yml` (`gate`). It runs
the brand-text assert, pinned `actionlint` v1.7.12, error-level `shellcheck`,
architecture documentation and Go comment checks, and offline CI-tool download
and docs-publish transport regressions. It does
**not** run module lint, module tests or coverage. Module suites are path-filtered.

---

## Change path → local commands

Copy from CI. Cross-tree changes: run each matching suite. `ROOT` = repo root.
`./scripts/check.sh` runs the matching local commands below for the paths the
branch changed and reports skipped checks; it does not replace the CI-only
suites (databases, coverage, `-race`, Playwright, Agent E2E).

### Every pull request → `ci` (`gate`)

No path filter. From the repo root:

```bash
python3 .github/scripts/test-ci-tool-downloads.py  # offline retries / cache / failures
./.github/scripts/actionlint.sh          # actionlint v1.7.12, all .github/workflows
./.github/scripts/shellcheck-error.sh    # shellcheck v0.11.0, --severity=error
python3 .github/scripts/test-publish-pages.py  # local Git; no deploy key or network
python3 .github/scripts/test-pr-policy.py  # local Git fixtures for PR policy
python3 .github/scripts/test-arch-metrics.py  # local Git fixtures for milestone metrics
python3 .github/scripts/test-oasdiff.py  # local Git fixtures for OpenAPI compatibility
go run ./cmd/gen-codingtools -check
go run ./cmd/gen-plugins -check
go test ./cmd/gen-plugins ./internal/buildmanifest
(go test ./internal/docguard ./internal/i18nguard -run '^(TestModuleDocumentation|TestNoChineseComments)$' -count=1)
```

`shellcheck-error.sh` covers repo-root `*.sh`, `scripts`,
`sandbox-gateway`, and `.github/scripts`. Warnings do not fail. This job is
not module proof.

The `go-race (server-core)` job also repeats the artifact-edit, panic recovery,
first-message reference, dialogue-fixture and sandbox busy/idle regressions
20 times under `-race`.

### Go application, plugin or server deployment files, or root `.golangci.yml` → `ci-server`

Working directory: repository root (golangci-lint v2.12, config `$ROOT/.golangci.yml`).

```bash
ROOT="$PWD"   # from repo root
golangci-lint run --config "$ROOT/.golangci.yml" ./...
go vet ./...
go run ./cmd/gen-configdoc -out docs/reference/CONFIGURATION.md -check
./scripts/with-test-postgres.sh go test ./...
./scripts/cover-check-server.sh 90
go test ./plugins/sandbox/runtime/ -count=1 -run 'TestRunAgent|TestReact'
```

Server database tests use isolated PostgreSQL schemas. The wrapper uses
`TEST_POSTGRES_DSN` when supplied or runs a disposable PostgreSQL 16 service
with Docker and removes it on exit. Running Go directly without a test DSN
skips the corresponding database cases.

The schema snapshot checks both MySQL and PostgreSQL. From the repository root, run the first two commands to start
the test services. Run the snapshot once both services are ready.

```bash
docker run --rm -d --name grasp-test-mysql -p 127.0.0.1:33306:3306 \
  -e MYSQL_ROOT_PASSWORD=grasp-test -e MYSQL_ROOT_HOST=% mysql:8.4
docker run --rm -d --name grasp-test-postgres -p 127.0.0.1:35432:5432 \
  -e POSTGRES_USER=grasp_test -e POSTGRES_PASSWORD=grasp-test postgres:16
TEST_MYSQL_DSN='root:grasp-test@tcp(127.0.0.1:33306)/' \
  TEST_POSTGRES_DSN='postgres://grasp_test:grasp-test@127.0.0.1:35432/grasp_test?sslmode=disable' \
  go test ./plugins/storage/database -run TestSchemaSnapshot -count=1 -v
docker stop grasp-test-mysql grasp-test-postgres
```

The MySQL test user needs permission to create and drop databases. Use dedicated
test services for both DSNs. Update the golden files with `-update` only for an
intentional schema change.

### Web app, plugin Web code, plugin manifests, profiles or OpenAPI → `ci-web`

Use Node 24 from `web/`. The plugin project in `plugins/tsconfig.json` inherits
the Web configuration and uses `web/node_modules`. The lint script also checks
the types in `plugins/*/web/`.

```bash
cd web
npm ci --no-audit --no-fund
npm run check:openapi
npm run lint
npx vue-tsc --noEmit
npm test -- --coverage
npm run build
```

Parallel job `web-e2e` runs `npm run test:e2e:ci` (critical-path Playwright
subset; install Chromium first). Fan-in job `web-gate` (`needs: [web, web-e2e]`,
`if: always()`) fails the workflow if either job failed or was cancelled.

**When this workflow runs, treat these three check names as merge-required:**
`web`, `web-e2e`, `web-gate`. Path filters mean non-web PRs skip `ci-web`; the
always-on `ci` / `gate` job does **not** replace `web-e2e`.

### `sandbox-gateway/gateway/**` → `ci-gateway`

```bash
ROOT="$PWD"
cd sandbox-gateway/gateway
golangci-lint run --config "$ROOT/.golangci.yml" ./...
go vet ./...
cd .. && ./scripts/cover-check.sh gateway 90
```

### Agent / model routing → `ci-agent-e2e`

Go **1.26.12**, Node **24**, Python 3, Docker. The workflow builds the real
server, gateway, runtime and sandbox image, runs every agent in a Docker
sandbox, and uses host model endpoints, real configurable CLIs and real scoped
MCP calls. It does not read `DEEPSEEK_API_KEY` or incur model API cost.
When this workflow runs, treat its `agent-switching` check as merge-required.
It does not replace the module gates above or the browser checks.

```bash
node --test sandbox-gateway/scripts/mock-agent-model.test.mjs sandbox-gateway/scripts/mock-chat-model.test.mjs sandbox-gateway/scripts/agent-platform-wire-fixture.test.mjs
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s sandbox-gateway/scripts -p 'test_agent_switching_test.py'
agent_e2e_dir="$(mktemp -d)"
docker build --build-arg BASE_IMAGE=ubuntu:22.04 --build-arg USE_CN_MIRROR=false -t universal-sandbox:agent-e2e sandbox-gateway/sandbox
docker build --build-arg SANDBOX_IMAGE=universal-sandbox:agent-e2e -f sandbox-gateway/scripts/agent-e2e-sandbox.Dockerfile -t grasp-agent-e2e-sandbox:local sandbox-gateway/scripts
(go build -o "$agent_e2e_dir/server" ./cmd/grasp)
(cd sandbox-gateway/gateway && go build -o "$agent_e2e_dir/gateway" ./cmd/server)
./scripts/build-sandbox-runtime.sh "$agent_e2e_dir/runtime"
python3 sandbox-gateway/scripts/test-agent-switching.py --server "$agent_e2e_dir/server" --gateway "$agent_e2e_dir/gateway" --runtime-bundle "$agent_e2e_dir/runtime/sandbox-runtime.tgz" --sandbox-image grasp-agent-e2e-sandbox:local --output "$agent_e2e_dir/results"
```

**Adding or removing a product Agent / coding-tool backend must update this
E2E coverage in the same change.** Keep
`sandbox-gateway/scripts/agent-e2e-matrix.json` equal to the product
`tool-capabilities` API; missing, duplicate and stale cases fail. Supply the
native CLI in the sandbox image (`AGENT_PROVIDERS`), protocol adapter, model/MCP round trip and reasoning
coverage. Every ordered pair of different tools must switch in the same
session/workspace. Supported reasoning levels must reach real model requests;
unsupported levels must be rejected. Include primary/auxiliary model changes,
original-history retrieval and file retention. A new backend must not silently
skip because credentials or a binary are absent.

Cursor and Trae currently require proprietary platform authorization, so the
free suite explicitly labels their CLI-wire fixtures; it does **not** claim
native vendor inference for them. All configurable CLIs are required native
processes. Keep this boundary explicit in CI summaries/artifacts and never
replace a missing required native CLI with a successful stub. A local
`--tools` debug subset is not full coverage and must not be used by the CI gate.

### `docs/**` → `ci-docs`

Working directory: `docs/` (Node 24). Homepage is static HTML under `site/`;
help pages are Markdown under `content/` (built to `public/`).

```bash
cd docs
npm ci --no-audit --no-fund
python3 scripts/test_comic_assets.py
npm run build
npm_config_registry=https://registry.npmjs.org npm run audit:check
# optional local preview (root-relative assets):
# BASE_PATH=/ npm run server
```

`audit:check` is the high/critical npm audit (`docs/scripts/audit-check.mjs`,
`docs/audit-allowlist.json`). The same command is the `npm audit (docs)` job
in `security.yml`. An expired allowlist entry fails the command.

For the full Pages build, `ci-docs` runs `npm run comics:fetch` and
`npm run build -- --require-comics`. A normal clone builds a lightweight preview.
On push to `main`, `ci-docs` also runs `.github/scripts/publish-pages.sh` when
Secret `PAGES_DEPLOY_KEY` is set (SSH deploy key with write access on
`cocofhu/approving-pages`).

### `sandbox-gateway/sandbox/**`, `sandbox-gateway/scripts/**`, `scripts/build-sandbox-runtime.sh` or `deploy/grasp/Dockerfile` → `ci-sandbox`

From `sandbox-gateway/`:

```bash
# Shell syntax + smoke (cwd: sandbox-gateway)
bash -n sandbox/scripts/startup.sh
bash -n sandbox/scripts/install-agent.sh
bash -n sandbox/scripts/claude-env.sh
bash -n sandbox/scripts/vnc-preview.sh
bash -n sandbox/scripts/desktop-session.sh
bash -n sandbox/scripts/grasp-bootstrap.sh
bash -n sandbox/scripts/services.sh
bash -n scripts/test-runtime-bootstrap.sh
bash -n scripts/test-runtime-e2e.sh
bash -n scripts/test-desktop-e2e.sh
bash -n scripts/test-inject.sh
bash -n scripts/test-git-auth.sh
bash -n scripts/test-agent-connect.sh
bash -n scripts/test-desktop-session.sh
bash -n scripts/cover-check-sandbox.sh
node --check scripts/agent-ws-check.mjs
node --check scripts/mock-chat-model.mjs
./scripts/test-inject.sh
./scripts/test-git-auth.sh
./scripts/test-runtime-bootstrap.sh
./scripts/test-desktop-session.sh
node --test scripts/mock-chat-model.test.mjs

# Sandbox Go (golangci and go vet from sandbox/; cover from sandbox-gateway/)
ROOT="$PWD/.."   # if cwd is sandbox-gateway; else set to repo root
(cd sandbox && golangci-lint run --config "$ROOT/.golangci.yml" ./...)
(cd sandbox && go vet ./...)
./scripts/cover-check-sandbox.sh 90

# Docker cli-tools stage (glab/gh) — as in ci-sandbox
# docker build --target cli-tools -t universal-sandbox-cli-tools:ci \
#   -f sandbox/Dockerfile sandbox/

# Full image + runtime bundle (slow; job sandbox-images, not the ci.yml gate).
# opencode mock chat always runs and does not need a vendor key.
# CURSOR_API_KEY, when set, still adds the real cursor chat; without it only
# that real chat is skipped. Trae handshake still needs TRAECLI_PERSONAL_ACCESS_TOKEN.
# ../scripts/build-sandbox-runtime.sh /tmp/rt
# docker build -t universal-sandbox:local sandbox/
# ./scripts/test-runtime-e2e.sh universal-sandbox:local /tmp/rt/sandbox-runtime.tgz
# RUNTIME_BUNDLE=/tmp/rt/sandbox-runtime.tgz ./scripts/test-agent-connect.sh universal-sandbox:local
```

---

## Sandbox image and runtime bundle (沙箱镜像与运行时包)

The sandbox image is environment only; Grasp's in-sandbox logic ships as a
runtime bundle served by the server through `GRASP_RUNTIME_URL` when creating
or cold-recreating a sandbox. Running sandboxes keep their installed Runtime. Details: `sandbox-gateway/sandbox/README.md`.

1. Logic changes (sandbox `scripts/`, `cmd/`, `internal/`, `web/`, page scripts)
   go into the runtime bundle: release the server. Do not rebuild the image for them.
2. Only system packages, Agent CLIs, toolchains, code-server, sshd and
   `grasp-bootstrap.sh` need a new sandbox image.
3. When the bundle starts depending on something new in the image, bump
   `sandbox-gateway/sandbox/IMAGE_LEVEL` in the same PR and add it to the image.
4. Do not change `grasp-bootstrap.sh` subcommands or exit codes; if you must,
   bump `IMAGE_LEVEL` too.
5. Release order: server first, then the sandbox image (a new image cannot
   start without a server that sets `GRASP_RUNTIME_URL`).

---

## Quality gates (hard numbers)

| Gate | Threshold / rule | Source |
|------|------------------|--------|
| Server Go coverage | ≥ **90** via `./scripts/cover-check-server.sh 90` | **Core unit-testable package subset**, not full `go test ./...` coverpkg |
| Gateway Go coverage | ≥ **90** via `./scripts/cover-check.sh gateway 90` | `ci-gateway` |
| Sandbox Go coverage | ≥ **90** via `./scripts/cover-check-sandbox.sh 90` | `ci-sandbox` |
| Web Lines coverage | ≥ **85** | `web/vite.config.ts` → `thresholds.lines` |
| golangci-lint | v2.12, root `.golangci.yml`: staticcheck SA*/S1*, errcheck, unused; `_test.go` excluded | ci-server / ci-gateway / ci-sandbox |
| go vet | `go vet ./...` in the repository root, `sandbox-gateway/gateway`, and `sandbox-gateway/sandbox` | ci-server / ci-gateway / ci-sandbox `sandbox-go` |
| actionlint | v1.7.12 via `./.github/scripts/actionlint.sh` | always-on `ci` |
| shellcheck | v0.11.0, `--severity=error`, via `./.github/scripts/shellcheck-error.sh` | always-on `ci` |
| govulncheck | v1.1.4 via `./.github/scripts/govulncheck-check.sh` on Go 1.26.x (patch ≥ 1.26.12; CI pins 1.26.12) | `security.yml` |
| docs npm audit | `npm run audit:check` in `docs/`, high/critical, official registry | `security.yml` |
| ESLint | `npm run lint` — **errors** fail; warnings allowed | `ci-web` |
| vue-tsc | `npx vue-tsc --noEmit` | `ci-web` |
| gen-configdoc | `go run ./cmd/gen-configdoc -out docs/reference/CONFIGURATION.md -check` | `ci-server` |

Do not invent new thresholds. Badge color bands on orphan `coverage-badges` are
not a substitute for these gates.

---

## Rerunning a failed test

Rerun failed jobs at most twice per PR after checking that the failing test's
repository dependencies and the CI workflow are unchanged. For Go tests, check
`go list -deps -test`, `go.mod` and `go.sum`. Record the test name, the failed
job link and the comparison against `main` in the PR. Open or update the issue
with the same evidence. See the [maintainer decision](https://github.com/cocofhu/grasp/pull/1507#issuecomment-7467220061).

Use `sandboxtest.WaitFor` or the existing event channels to wait for sandbox
state. In Playwright, use retrying assertions for element, focus, and iframe
readiness. Measure layout after the assertion succeeds.

---

## Before opening a PR

- [ ] Run the local gates for every tree you touched (cross-tree → run each suite).
- [ ] Do not commit secrets, local config, generated artifacts, or org-private URLs.
- [ ] Land via PR into `main`; do not push protected `main` directly.
- [ ] Commands and thresholds were not invented — verified against `ci-*.yml`,
      cover scripts, and `web/vite.config.ts`.

---

## Known pitfalls (short)

1. **Project and session scope** — Workspaces in the same project share a sandbox.
   Use the session ID for tools, artifacts, previews and history. A sandbox ID
   alone cannot identify a conversation.
2. **Path-filtered CI blind spot** — Docs-only / root-only / cross-module PRs may
   skip module jobs. The always-on `ci` gate runs actionlint and shellcheck,
   and is still not module proof. Still run local suites for trees you actually touched.
3. **Runtime updates** — Build Server, Runner and the Runtime bundle together.
   Existing projects load the new bundle on cold recreation. Test credentials,
   repository checkout, desktop and IDE startup in a new project.

4. **Preview script** — Edit `plugins/page-harness/assets/preview-pick.js`.
   Go and Vite use the same source. Verify previews with the plugin enabled
   and with `cmd/gen-plugins/testdata/without-page-harness.yaml` selected.
5. **Queue recovery** — Rebuild chat state from the session's pending turns,
   receipts and messages. A client retry carries the original request ID.
6. **Chinese text in server code** — Shell copy belongs in `web/src/locales` and plugin translations in `plugins/<name>/locales`. An API
   error carries an `apperr` code the browser translates, or is a catalog error
   (`i18n.NewError`) the server renders in the request's `Accept-Language`.
   Built-in Agent instructions and MCP descriptions use `i18n.EN` regardless
   of the browser locale. Preserve user-supplied text. After changing Chinese in
   `plugins/<name>/messages/locales/zh-CN`, update the matching `en` catalog
   and run `go test ./kernel/i18n -update` from the repository root.
   `internal/i18nguard` fails on any Chinese string literal outside the entries of
   its `allowlist.json`, each of which states why it stays.
7. **Enum literals in server code** — A fixed set of string values is a named
   type marked `//grasp:enum`, with its constants in the same file. Define
   persisted and API values in the owning plugin, as in
   `plugins/conversation/records/api/message/enums.go`. Compare, assign and
   query with the constants. Name an external protocol value as a constant.
   `internal/enumguard` rejects literals used as an enum type, bare snake_case
   literals compared with plain strings or written to status-like fields,
   status literals in GORM queries and map writes, statuses hard-coded in SQL,
   comparisons between interface values and enum types, and fields of this
   module compared with `string(enum)` while still typed `string` (make the
   field the enum type, or list an open-ended field in
   `internal/enumguard/field_allowlist.json` with the reason). Send ordinary strings
   for enum values in in-process event payloads. Use `string(enum)`
   when comparing against an interface holding an ordinary string. Every
   match for the bare comparison and status-like field rules fails the guard.
   An `allowlist.json` entry must use `path#Decl` and explain why the literal stays.
   A type with a single value that never types a field is a plain constant, not an enum.
8. **API error codes** — Browser-facing errors are `*apperr.Error` values with a
   typed `apperr.Code` from `plugins/<name>/errors.yaml` or `kernel/errors/errors.yaml`, written by
   `writeError` / `writeErrorStatus` (handlers) or `writeAuthError` (auth). One
   code means one thing and keeps one HTTP status. Declare `kind` and supply both languages in
   the owner’s `locales/{en,zh-CN}.json`; views render `codedErrorMessage(e)` and must
   not keep their own code lists. Never build `gin.H{"error": ...}` /
   `{"code": ...}` responses or put a code in `errors.New`; generator tests and
   `enumguard` reject them. Run `go run ./cmd/gen-errcodes` to regenerate
   `kernel/errors/codes_gen.go`, each owning plugin’s `api/errcodes` package,
   registration imports and the two Web error manifests. Preserve the wire
   `code`, namespaced `id` and `kind`. Errors the server renders into stored
   records use `i18n.NewError` instead (see `docs/dev/agent-i18n.md`).
9. **Module boundaries in server code** — The root and plugin `architecture.json` files
    assign each package to a module, give each module a layer
    (platform < domain < app < entry < root) and list the modules it may use.
    `internal/archguard` fails when code uses a higher layer or an undeclared
    module, touches another module's table, or grows a package past 6,000
    non-test lines. Fix the dependency instead of adding an allowlist entry; an
    entry must say why it stays and which issue removes it. Put new code in the
    module that owns its tables. Keep domain contracts and implementations
    under `plugins/<name>/`. Read its `README.md` and `plugin.yaml`, declare
    external dependencies in `Inputs`, and publish capabilities in `Outputs`
    from `plugin.go`. After changing wiring, run `go run ./cmd/gen-plugins`.
    Packages inherit the closest module `dir`.
    Use `packages` for exact exceptions and register new models through the
    plugin's schema provider in the same PR. See "Where new behavior goes" in
    `docs/content/guide/modules.md`. A module api package exports at most 40 names.
    Call another module through its `api` package. Existing imports of other
    modules' implementation packages are legacy; do not add new ones.
    Swappable capabilities are seams (definition, provider, consumer) with a compile-time registry and contract tests; see SEAM.md in each definition package.
    A transaction may span modules only inside an app-layer unit of work registered in `architecture.json`; module stores reach the database through `database.Handle.For(ctx)`.
    `Handle.Connection()` returns the raw handle outside the caller's
    transaction and is not for new code. These boundaries are checked by
    guards, not by the compiler, and `api` types are not yet tested to
    round-trip through JSON.
10. **Engineering gates** — Refactors must not change behavior: JSON snapshots,
    the database schema snapshot and test assertions stay the same, and `move:`
    commits contain only renames and import changes. Never add the
    `arch-exception` or `schema-change` label, raise an allowlist entry or a cap,
    or weaken a guard or lint rule; a maintainer decides those. `pr-policy`
    fails when rule files, allowlists or the schema snapshot change without the
    maintainer's label. New package registrations and route prefixes for
    existing modules can be added directly. Moving or removing registrations,
    changing module definitions or editing global architecture policy requires
    the maintainer's label.
11. **Documentation and comment language** — Write `MODULE.md`, `SEAM.md`,
    and Go comments in English. Follow the existing i18n rules for user-facing
    text. Use the [module template](docs/dev/module-template.md) and
    [seam template](docs/dev/seam-template.md). Refresh a module's owned tables
    and allowed dependencies from schema providers and architecture files with
    `go test ./internal/docguard -run '^TestModuleDocumentation$' -args -update-module-docs`
    from the repository root. Keep relative links resolvable and remove comment
    exceptions as the original comments are translated.

---

## Do not touch

1. Secrets, local config, generated artifacts, org-private URLs.
2. `.github/workflows` and publish/image contracts unless the task explicitly requires it.
3. Orphan `coverage-badges` branch payload.
4. Direct push to protected `main`.
