# Contributing to Grasp

Short, hard Agent/contribution rules (path→commands, gates, pitfalls, do-not-touch):
see [`AGENTS.md`](AGENTS.md).

Before contributing, read [`CODE_OF_CONDUCT.md`](CODE_OF_CONDUCT.md) and
[`SECURITY.md`](SECURITY.md).

## Development setup

- Before opening a pull request: `./scripts/check.sh` runs the local CI checks
  for the trees your branch changed (`--all` for every check, `--full` for the
  full test suites, `--base REF` to compare with another branch). Missing tools
  show as `SKIP` with an install hint. The full database matrix, coverage, `-race`,
  Playwright and Agent E2E still run only in CI.
- Run server tests with `./scripts/with-test-postgres.sh go test ./...`.
  The script uses `TEST_POSTGRES_DSN` or starts a temporary PostgreSQL 16
  container on loopback and removes it after the command. For a local
  database, use a dedicated test URI with permission to create schemas.
  Each fixture creates and drops its own schema. Set `TEST_MYSQL_DSN`
  for the MySQL cases. Direct `go test` skips tests for unconfigured
  databases. See [the database commands](AGENTS.md#change-path--local-commands).
- Web and plugin front ends: `cd web && npm ci && npm run lint && npm test && npx vue-tsc --noEmit`
- Web critical e2e (same subset as CI `web-e2e`): see [Critical-path Playwright e2e](#critical-path-playwright-e2e)
- Docs site: `cd docs && npm ci && npm run build` (preview: `BASE_PATH=/ npm run server`)
- Configuration doc: `go run ./cmd/gen-configdoc -out docs/reference/CONFIGURATION.md -check`
- Full local development stack: `./start.sh dev -d` (source/HMR; gateway
  sources live in `sandbox-gateway/`). Default `./start.sh -d` pulls published
  GHCR images via `compose.release.yaml`.

### Static checks (lint)

CI appends these gates alongside existing vet/tests/`vue-tsc` (nothing is
replaced). Use the same commands locally before opening a PR.

**Go** — shared root config [`.golangci.yml`](.golangci.yml) (golangci-lint v2.12).
Enabled on non-test code: `staticcheck` SA*/S1*, `errcheck`, and `unused`.
`_test.go` stays excluded. Install the v2.12 binary
(`go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.12.0`
or the [official releases](https://golangci-lint.run/docs/welcome/install/)),
then from each module directory:

```bash
# from repo root
ROOT="$PWD"
(golangci-lint run --config "$ROOT/.golangci.yml" ./...)
(cd sandbox-gateway/gateway && golangci-lint run --config "$ROOT/.golangci.yml" ./...)
(cd sandbox-gateway/sandbox && golangci-lint run --config "$ROOT/.golangci.yml" ./...)
```

`go vet ./...` runs in `ci-server`, `ci-gateway`, and the `sandbox-go` job of
`ci-sandbox` (from `sandbox-gateway/sandbox`).

Matching workflows: `ci-server`, `ci-gateway`, `ci-sandbox` (sandbox-go job).

**Workflows and shell** — always-on [`.github/workflows/ci.yml`](.github/workflows/ci.yml)
(every pull request and push to `main`, no path filter). These do not replace
module tests or coverage.

```bash
# from repo root; downloads pinned actionlint v1.7.12 and shellcheck v0.11.0
python3 .github/scripts/test-ci-tool-downloads.py
./.github/scripts/actionlint.sh
./.github/scripts/shellcheck-error.sh
```

The download regression tests run offline. Pinned tool downloads retry network
failures up to three times, extract only after a complete download, and remove
temporary files on failure. Lint failures are never retried.

`actionlint` checks every file under `.github/workflows`. `shellcheck-error.sh`
runs shellcheck `--severity=error` on repo-root `*.sh`,
`scripts`, `sandbox-gateway`, and `.github/scripts`. Warnings do not fail.
An exemption is a `# shellcheck` directive with a reason comment, and it must
not change the script's behavior. A workflow syntax or expression error, or a
shell error, fails the job. There is no `continue-on-error` on these steps.

**Web** — ESLint (flat config in `web/`) coexists with `vue-tsc` (types stay on
`vue-tsc`; ESLint is not type-aware in this first pass). CI fails on ESLint
**errors** only; warnings are allowed:

```bash
cd web && npm ci && npm run lint && npx vue-tsc --noEmit
```

Matching workflow: `ci-web` (`web` job).

### Critical-path Playwright e2e

When `web/**` (or `ci-web.yml` / coverage badge scripts) change, `ci-web` runs
three checks in parallel / fan-in:

| Check (job name) | Role |
|------------------|------|
| `web` | lint, vue-tsc, unit+coverage, build |
| `web-e2e` | critical-path Playwright subset (mock vite.e2e harness; no real backend) |
| `web-gate` | always-on fan-in of `web` + `web-e2e`; fails if either failed/cancelled |

**Required for merge when this workflow runs:** `web`, `web-e2e`, and `web-gate`.
Non-web path changes do not trigger `ci-web`, so these three are not in play;
the always-on `ci` / `gate` job is **not** a substitute for `web-e2e`.

`test:e2e:ci` covers the critical paths below; the exact spec list is maintained
in [`web/package.json`](web/package.json). The suite exercises project and
conversation workspaces, file attachments, artifact previews, installation
settings, onboarding, model routing and mobile browser behavior.

Run the CI suite locally with

```bash
cd web && npm ci && npx playwright install chromium webkit && npm run test:e2e:ci
```

Run the mobile projects, settings, navigation and artifact checks on both
Chromium and WebKit with

```bash
cd web && npm run test:e2e:mobile:critical
```

Run the full desktop suite with `npm run test:e2e`. Set `E2E_PORT` to use a
different local port for any of these commands, for example
`E2E_PORT=5184 npm run test:e2e`. The `web-e2e` job runs the critical subset
and uploads `playwright-report/` and `test-results/` artifacts on failure.
Do **not** put the full suite or whole `project-detail.spec.ts` into
`test:e2e:ci`.

**Branch protection (maintainers):** mark `web`, `web-e2e`, and `web-gate` as
required status checks for PRs into `main` (rulesets / classic protection).
Code-side `web-gate` still fails the workflow when e2e fails even if protection
is not updated yet.

Further tightening (more Go linters, stricter ESLint rules, optional type-aware
ESLint) can ratchet without changing this layout. Do not raise the coverage
numbers below, and do not put the full Playwright suite or `release-smoke` on
every pull request.

Never commit credentials, local configuration, generated databases, or
organization-only URLs to public examples.

## Repository layout

```
grasp/
├── cmd/                    Main service (cmd/grasp), generators and diagnostics
├── kernel/                 Plugin registry, lifecycle and scope
├── profiles/               Product selections for full, development, headless and minimal
├── plugins/                Plugin-owned APIs, implementations, messages and Web contributions
├── internal/               Process infrastructure, generated assembly, guards and test helpers
├── deploy/grasp/           Image definitions and server configuration
├── web/                    Vue 3 application and dependencies for plugin front ends
├── scripts/                Build, packaging and end-to-end checks
├── sandbox-gateway/        Vendored gateway + universal sandbox image
├── docs/                   Project site (static HTML) + help (Markdown)
├── docker-compose.yml      Dev/source stack (./start.sh dev)
├── start.sh                Default: pull GHCR + up; dev/source via ./start.sh dev
├── compose.release.yaml    Published-image stack (./start.sh default)
├── release-smoke.sh        Clean-Linux release smoke
├── GATEWAY.md              Gateway contract
└── .github/                Issues, PRs, Actions
```

### Project site (`docs/`)

Static HTML homepage in [`docs/site/`](docs/site/); help/guide pages are Markdown
in [`docs/content/`](docs/content/). `npm run build` writes `docs/public/`.

Matching workflow: `ci-docs`. On push to `main`, the job publishes `public/` to
the standalone Pages repo [`cocofhu/approving-pages`](https://github.com/cocofhu/approving-pages)
when Secret `PAGES_DEPLOY_KEY` is configured.

**One-time GitHub setup (maintainers):**

1. Create public empty repo `cocofhu/approving-pages`.
2. Settings → Pages → Deploy from branch `main` / root (or `/ (root)`).
3. Generate an ed25519 keypair for publish only, e.g.
   `ssh-keygen -t ed25519 -C approving-pages-deploy -f approving-pages-deploy -N ""`.
4. On `cocofhu/approving-pages`, add the **public** key as a Deploy key with
   **Allow write access**.
5. On `cocofhu/grasp`, add the **private** key as Secret `PAGES_DEPLOY_KEY`.
6. Optional: set the Grasp repo Homepage to
   `https://www.approving-ai.com/`.

## Release images and smoke

Pushing a `v*` tag runs:

- `publish-image` → `ghcr.io/cocofhu/grasp`
- `publish-gateway` → `ghcr.io/cocofhu/sandbox-gateway`
- `publish-sandbox` → `ghcr.io/cocofhu/universal-sandbox`

`publish-sandbox-desktop` also builds and tests the desktop variant on top of
the new sandbox image. Check the desktop tag before announcing it.

A release is complete only when all three core workflows succeed. If any job fails,
re-run the failed workflow via **Actions → workflow_dispatch** (e.g. re-run
`publish-sandbox` for an existing `v*` tag).

Sandbox builds are large (often 30–90+ minutes). Packages may start private;
set them Public under GitHub → Packages if anonymous pulls are required.

Default tags used by `./start.sh` (overridable in `.env`):

- `ghcr.io/cocofhu/grasp:6.0.0-rc.1`
- `ghcr.io/cocofhu/sandbox-gateway:6.0.0-rc.1`
- `ghcr.io/cocofhu/universal-sandbox:6.0.0-rc.1`
  (one image for every `acpBackend`; `SANDBOX_IMAGE` configures it on the gateway as `SBGW_DOCKER_IMAGE` — used by release-smoke).

### release-smoke (manual; not a PR required check)

Workflow: `.github/workflows/release-smoke.yml`.

| Trigger | Behavior |
|---------|----------|
| `workflow_dispatch` | Intended entry: run after digest-pinned GHCR images exist |
| `v*` / other tags | Run manually once the three versioned images are available |
| Pull requests | **Not** triggered — do not add as a per-PR required check |

Enter the published version without the leading `v` (for example, `6.0.0-rc.1`).
The job pulls the three versioned images and resolves their digests. It
passes those immutable references to `./release-smoke.sh` as `GRASP_IMAGE`,
`SANDBOX_GATEWAY_IMAGE` and `SANDBOX_IMAGE`, then uploads `release-evidence/`.
The multi-GB downloads make this a manual release check.

Local equivalent after images are available:

```bash
export GRASP_IMAGE='ghcr.io/cocofhu/grasp@sha256:...'
export SANDBOX_GATEWAY_IMAGE='ghcr.io/cocofhu/sandbox-gateway@sha256:...'
export SANDBOX_IMAGE='ghcr.io/cocofhu/universal-sandbox@sha256:...'
# compose.release.yaml hands SANDBOX_IMAGE to the gateway (SBGW_DOCKER_IMAGE).
./release-smoke.sh
```

The smoke script creates a temporary Compose project with a fresh PostgreSQL
instance and separate Server and Runner databases. It checks first-admin setup with Python 3 before running the demo.

Optional future: a weekly/nightly `schedule` for maintainers — not required for
merge quality gates today.

Dev-only local sandbox image:

```bash
./start.sh sandbox       # build universal-sandbox:local
```

### Sandbox agent chat check

`ci-sandbox` job `sandbox-images` runs `sandbox-gateway/scripts/test-agent-connect.sh`.
That script always runs one opencode chat against a host-side mock chat model
(fixture `ci-e2e`, assistant text `GRASP_AGENT_E2E_OK`, `finish_reason=stop`).
The container reaches the mock through `host.docker.internal`. No
`CURSOR_API_KEY` is required for this path. When that key is set, the script
still runs the original real cursor chat as well; without the key only the
real cursor chat is skipped. Trae still skips its handshake unless
`TRAECLI_PERSONAL_ACCESS_TOKEN` is set. This chat check is not part of the
always-on `.github/workflows/ci.yml` gate.

The mock contract test does not build `universal-sandbox`. From
`sandbox-gateway/`:

```bash
node --test scripts/mock-chat-model.test.mjs
```

Same mock chat as CI, after the image and runtime bundle exist:

```bash
cd sandbox-gateway
../scripts/build-sandbox-runtime.sh /tmp/rt
docker build -t universal-sandbox:local sandbox/
RUNTIME_BUNDLE=/tmp/rt/sandbox-runtime.tgz ./scripts/test-agent-connect.sh universal-sandbox:local
```

## Security scans (CodeQL and friends)

Workflow: `.github/workflows/security.yml` (push to `main`, every PR, weekly
schedule). Jobs: CodeQL (go + javascript-typescript), `npm audit` (web and
docs, high+), `govulncheck` (server, gateway, sandbox), gitleaks. New jobs do
not read repository secrets. A failed audit or vuln scan fails the job; none
of them set `continue-on-error`.

- `npm audit` runs as `npm run audit:check` in `web/` and in `docs/` (official
  registry `https://registry.npmjs.org`). A high/critical advisory with **no
  patched release** that only reaches dev/build tooling may be added to
  `web/audit-allowlist.json` or `docs/audit-allowlist.json` with `id`,
  `reason`, and `expires` (a few months out). Expired entries fail the check
  even after npm stops reporting them. Remove the entry once a fix ships.

```bash
cd docs && npm_config_registry=https://registry.npmjs.org npm run audit:check
```

- `govulncheck` v1.1.4 scans the root Go module, `sandbox-gateway/gateway`, and
  `sandbox-gateway/sandbox` for called-symbol vulnerabilities. Use Go 1.26.x
  with a patch of at least 1.26.12, matching the version pinned in CI. Called
  findings fail unless listed in `govulncheck-allowlist.json` with `id`,
  `module`, `reason`, and `expires`. Expired entries fail the check.

```bash
# from repo root, with Go 1.26.12 or a newer 1.26 patch on PATH
./.github/scripts/govulncheck-check.sh
```

- A failing CodeQL **analyze** job turns the corresponding PR check red.
- **Job green ≠ default branch has zero open alerts.** Historical / residual
  findings can remain under Security → Code scanning after analyze succeeds.
  After merging security-sensitive changes, spot-check that UI (acceptance item
  for maintainers).
- Easy residual patterns: incomplete multi-character sanitization (e.g. strip
  tags with `/<[^>]+>/g` then re-interpret HTML — see
  `web/src/plugins/api/shared/highlightJson.test.ts`); boolean / flag “sanitizers” that do not
  break taint for CodeQL; DOM reinterpret after encode. Prefer sink hardening
  and fixture tests over dismissing alerts.
- CodeQL is **not** currently a branch-protection required check; treat
  post-merge scanning review as complementary to CI green.

## Coverage badges

README shows `coverage-web` / `coverage-sandbox` / `coverage-server` /
`coverage-gateway` via shields.io Endpoint Badges. Endpoint JSON lives on the
orphan `coverage-badges` branch and is updated only when the corresponding
workflow succeeds on the default branch (`ci-web` / `ci-sandbox` / `ci-server` /
`ci-gateway`). Failed or skipped coverage runs do not overwrite the last
successful value. Color bands: ≥85% green, 70–84% yellow, below 70% orange;
cold start is `n/a` / lightgrey.

Because those workflows are path-filtered, a module badge stays at its last
successful percent until that module’s paths change again — expected lag, not a
badge outage. There is no coverage SaaS.

## Contributing under the module architecture

The server compiles the plugins selected by a product profile into one binary.
[`profiles/full.yaml`](profiles/full.yaml) selects all 19 plugins. Each plugin
has a `README.md`, a `plugin.yaml` manifest, an `architecture.json` module map
and a `plugin.go` entry point. Declare external dependencies in `Inputs` and
publish the capabilities other plugins can use in `Outputs`. The generator
checks their types and writes the calls to `Register` in dependency order.
Run `go run ./cmd/gen-plugins` after changing the wiring and
`go run ./cmd/gen-plugins -check` to verify generated files. See the
[plugin guide](docs/dev/feature-plugins.md) for profile builds and tests.

The root [`architecture.json`](architecture.json) defines layers, host packages,
units of work and seams. Each plugin keeps its
own modules, permitted dependencies and route prefixes in
`plugins/<name>/architecture.json`. A package belongs to the nearest module
directory unless an exact `packages` entry assigns it elsewhere. Each table
belongs to the module that registers its model through a schema provider.
[`internal/archguard`](internal/archguard)
and the other guards check these rules in CI. The full rules are item 10 to 12
of the known pitfalls in [`AGENTS.md`](AGENTS.md).

Before you open a server pull request:

- **Find the owning module.** Check the plugin's `README.md`, the nearest
  `architecture.json` and the module's `MODULE.md`. Put new code in the module
  that owns its tables. Keep reusable domain types in the owning plugin's API,
  such as `plugins/code-hosting/api/gitref` for Git references or
  `plugins/preview/api` for preview access.
  [Where new behavior goes](docs/content/en/guide/modules.md#where-new-behavior-goes)
  covers coding tools, built-in tools, @ reference sources and plugins.
- **Call other modules through their `api` package.** Some existing code still
  imports implementation packages of other modules. Do not copy that pattern.
- **Register what you add.** Register tables with the owning plugin's schema
  provider and add route prefixes to its `architecture.json`. A package
  under a module's `dir` inherits its owner automatically. A new or changed HTTP route
  also updates the module's `plugins/<name>/openapi/paths/<module>.yaml` (shared schemas
  live in `plugins/http/openapi/components/`). Then run `npm run gen:openapi` in `web/`
  to refresh the generated types.
- **When a guard fails, fix the dependency.** Do not add an allowlist entry,
  raise a cap or weaken a rule. If you think an exception is needed, explain
  why in the pull request. Only a maintainer adds the `arch-exception` label
  (rule files, allowlists, guards) or the `schema-change` label (database
  schema snapshot).
- **Keep moves separate from changes.** A commit whose subject starts with
  `move:` may only rename files and adjust imports. `pr-policy` checks this.
- **Write in English** in Go comments, `MODULE.md` and `SEAM.md`. UI copy
  belongs in `web/src/locales`. Keep server translations in the owning
  plugin's `messages/locales/` catalogs. Declare API error codes in that
  plugin's `errors.yaml` and run `go run ./cmd/gen-errcodes`.
- **Add a development log entry** as described in
  [`docs/dev/devlog/README.md`](docs/dev/devlog/README.md). Edit
  `CHANGELOG.md` only for user-visible changes.
- **Resolving conflicts in shared files.** Each plugin has its own manifest.
  The OpenAPI sources are split the same way (`plugins/<name>/openapi/paths/<module>.yaml`),
  and the generated types in `web/src/lib/api/generated/` have one file per
  module. When a rebase conflicts in a module manifest or an OpenAPI source,
  keep both sides' entries, then run the architecture guards. Never resolve
  the generated types by hand: resolve the source, then run
  `npm run gen:openapi` in `web/`.

Pull requests from forks:

- `pr-policy` fails when a protected path in
  [`.github/pr-policy.json`](.github/pr-policy.json) changes without the
  maintainer's label. You may add a new package registration or route prefix
  to an existing module. Changes to module definitions, moved or removed
  registrations and changes to global architecture policy need the label.
- Workflows on fork pull requests run without repository secrets. The Agent
  connection test in `ci-sandbox` then skips the handshakes that need vendor
  credentials and only checks that those clients load. If you change an Agent
  adapter or the sandbox image, say so in the pull request so a maintainer can
  re-run the check with credentials.

## Changes and pull requests

1. Create a focused branch from the current default branch.
2. Add tests for behavior changes and update `README.md` /
   `deploy/grasp/README.md` / `GATEWAY.md` / `docs/reference/CONFIGURATION.md` when public
   behavior, commands, configuration, or links change.
3. Run the relevant checks above. Generated configuration docs must be current
   (`go run ./cmd/gen-configdoc`).
4. Use a concise commit subject describing why the change is needed.
5. Open a pull request with the problem, solution, risk, and test evidence.

Keep pull requests reviewable. Avoid unrelated formatting or refactors.
Maintainers may ask for a smaller follow-up when a proposal crosses security,
compatibility, or release-contract boundaries.

## Reporting problems

Use the issue templates for reproducible defects and feature proposals. Do not
include secrets or vulnerability details. Security reports follow
[`SECURITY.md`](SECURITY.md).
