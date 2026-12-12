# Module release review

This guide accompanies the `release/modules` review for [Discussion #1466](https://github.com/cocofhu/grasp/discussions/1466). The maintainer requested a same-database upgrade rehearsal and three-dialect end-to-end evidence before the aggregate PR. Record the exact HEAD and test results in the review PR and in the discussion. [Maintainer review](https://github.com/cocofhu/grasp/discussions/1466#discussioncomment-20237911)

The fixtures in `scripts/release-acceptance.py` exercise the historical
`release/modules` revisions, including their public approval endpoints.
Use the [workflow session upgrade guide](workflow-session-upgrade.md) when
moving from that release to the session-only workflow engine.

## Review the module boundaries

Use [the module manifests](../../server/modules/) and [architecture manifest](../../server/architecture.json) for layer, route, table and dependency ownership. The [module guide](../content/guide/modules.md) describes where new code belongs. Follow existing contracts from these module notes.

| Owner | Module notes |
| --- | --- |
| Identity and sharing | [Identity](../../server/internal/identity/MODULE.md), [Share](../../server/internal/share/MODULE.md) |
| Workflow and Run | [Workflow](../../server/internal/workflow/MODULE.md), [Run](../../server/internal/run/MODULE.md), [Inbox](../../server/internal/inbox/MODULE.md), [Lifecycle](../../server/internal/lifecycle/MODULE.md) |
| Solo and Sandbox | [Solo](../../server/internal/solo/MODULE.md), [Soloflow](../../server/internal/soloflow/MODULE.md), [Sandbox](../../server/internal/sandbox/MODULE.md), [Sandboxops](../../server/internal/sandboxops/MODULE.md) |
| Artifacts and workspace | [Artifact](../../server/internal/artifact/MODULE.md), [Preview](../../server/internal/preview/MODULE.md), [Workspace](../../server/internal/workspace/MODULE.md), [Workspacechanges](../../server/internal/workspacechanges/MODULE.md), [Project](../../server/internal/project/MODULE.md) |
| Models and integrations | [Agentcatalog](../../server/internal/agentcatalog/MODULE.md), [Credential](../../server/internal/credential/MODULE.md), [Modelconfig](../../server/internal/modelconfig/MODULE.md), [Visitmodel](../../server/internal/visitmodel/MODULE.md), [Reference plugin](../../plugins/reference/server/MODULE.md) |
| Platform records | [Audit](../../server/internal/audit/MODULE.md), [Notification](../../server/internal/notification/MODULE.md), [Reporting](../../server/internal/reporting/MODULE.md), [Tokenledger](../../server/internal/tokenledger/MODULE.md) |
| Agent execution and conversation | [Chatcmd](../../server/internal/chatcmd/MODULE.md), [Chatsession](../../server/internal/chatsession/MODULE.md), [Codexlogin](../../server/internal/codexlogin/MODULE.md), [Engine](../../server/internal/engine/MODULE.md), [Handoff](../../server/internal/handoff/MODULE.md), [History](../../server/internal/history/MODULE.md), [MCP](../../server/internal/mcp/MODULE.md), [Nodereg](../../server/internal/nodereg/MODULE.md), [Onboarding](../../server/internal/onboarding/MODULE.md), [Runtime](../../server/internal/runtime/MODULE.md) |
| Entry points and platform | [Browser](../../server/internal/browser/MODULE.md), [HTTP](../../server/internal/http/MODULE.md), [Pagebridge](../../server/internal/pagebridge/MODULE.md), [Platform](../../server/internal/platform/MODULE.md), [Root](../../server/internal/root/MODULE.md), [Sandboxgw](../../server/internal/sandboxgw/MODULE.md), [SSH gateway](../../server/internal/sshgateway/MODULE.md), [Testkit](../../server/internal/testkit/MODULE.md) |

The documentation gate introduced in #1603 checks 42 module notes and eight seam notes against the manifest, including generated ownership and dependency sections and relative links. Its companion comment check starts with 344 existing comment fingerprints across 84 files. Follow [server OpenAPI](../../server/openapi/) for HTTP and the generated frontend types. Review the split, lifecycle and transaction work through [#1472](https://github.com/cocofhu/grasp/issues/1472), [#1473](https://github.com/cocofhu/grasp/issues/1473), and [#1474](https://github.com/cocofhu/grasp/issues/1474). [Documentation gate](../../server/internal/docguard) · [#1603](https://github.com/cocofhu/grasp/pull/1603)

## Rehearse the upgrade

Run on Linux with Go 1.26.12, Python 3, a C compiler, and local disposable MySQL 8.4 and PostgreSQL 16 services. The database accounts need to create, clone and drop the run's uniquely named databases. Use loopback connections and newly created test storage. Git must have both exact commits. The script builds binaries from tracked files of those commits and compiles its fixture helper against the selected `main` revision. It does not copy a developer database. [Acceptance runner](../../scripts/release-acceptance.py)

```bash
export GRASP_ACCEPTANCE_MYSQL_ADMIN_DSN='root:acceptance-db-password@tcp(127.0.0.1:33060)/'
export GRASP_ACCEPTANCE_POSTGRES_ADMIN_DSN='postgres://acceptance:acceptance-db-password@127.0.0.1:54320/postgres?sslmode=disable'
main_commit=$(git rev-parse origin/main)
release_commit=$(git rev-parse origin/release/modules)
acceptance_dir=$(mktemp -d)
python3 scripts/release-acceptance.py \
  --main-ref "$main_commit" --release-ref "$release_commit" \
  --output "$acceptance_dir/upgrade"
```

The DSNs above assume disposable instances on those ports. Provide your test instance's ports and synthetic credentials. The MySQL administration DSN leaves the database name empty. The fixture client adds `parseTime=true` to application DSNs for Go datetime scanning and retains the server's strict SQL mode. PostgreSQL uses a local URI for the `postgres` maintenance database. Select individual dialects by repeating `--driver sqlite`, `--driver mysql`, or `--driver postgres`.

Each run uses `main` to create a workspace identity, workflows, a synthetic credential and a share link. It exercises the original Run HTTP API and saves a historical Solo transcript and file artifact using `main`'s persistence code. SQLite and PostgreSQL use the Run created by the original HTTP entry. On MySQL, the script records the strict-mode creation error when it matches #1589. It uses the original model to prepare a historical waiting Run with a valid persisted start time for read compatibility. When the release fixes this error, the script waits for the newly created Run to reach `completed` before continuing the acceptance checks. When both versions reproduce the error, a successful rehearsal reports `pass_with_known_issue`. [#1589](https://github.com/cocofhu/grasp/issues/1589)

After shutting down `main`, the runner starts the release binary directly on the original database and file store. It checks readiness, authenticated Run and Solo reads, the Solo transcript, artifact listing and download bytes, credential metadata without the plaintext value, and both authenticated and public views of the original share. The HTTP evidence retains the Run elapsed time and the share countdown and compares their change with the time between the reads. Persisted fields must match. The public-share nonce is minted on every request and omitted from the comparison.

For performance, the pre-upgrade dataset is copied independently for each version and each round, including the file store. SQLite uses its backup interface, PostgreSQL uses a database template, and the MySQL copy uses table definitions and existing rows with strict mode intact. Each pair alternates which version starts first. Measure process launch to the first healthy response, Linux `VmRSS` after warming each endpoint, and client elapsed time through the full response. Use the same host and workload. Record the raw samples and compare median and nearest-rank P95. Report host contention and the configured sample counts with the numbers. The default is five starts per version and thirty samples per endpoint per start. Use `--startup-rounds` and `--requests` for smaller rehearsals.

Retain `revisions.json`, `sampling.json`, the combined `summary.json`, and each driver's own `summary.json`, logs and `samples.json`. A startup or HTTP mismatch identifies the failing dialect and check. A browser failure stays visible while the runner continues independent checks. Record any repeats against the same code and setup. Fixture databases are dropped at the end of the run. Only logs, HTTP evidence and measurement samples remain in the requested output directory.

## Run the end-to-end suites on the Docker runner

Use an isolated Linux GitHub runner checkout for each matrix cell, Docker and Compose, Go 1.26.12, Node 24, Python 3, and the matching images and runtime bundle. Give each dialect and suite its own empty test database. Keep the MySQL server's default strict mode. Use loopback ports for the database services. The restart suite uses host networking for the application container, so its database host is the runner's loopback address. [Agent workflow](../../.github/workflows/ci-agent-e2e.yml) · [Restart workflow](../../.github/workflows/e2e-restart.yml)

On a fresh test runner, these commands provide the database services from the upgrade example. Use distinct container names or runner jobs for concurrent cells. Wait for the respective version query to succeed before running the tests.

```bash
docker run -d --rm --name grasp-acceptance-mysql -p 127.0.0.1:33060:3306 \
  -e MYSQL_ROOT_HOST=% -e MYSQL_ROOT_PASSWORD=acceptance-db-password mysql:8.4
docker run -d --rm --name grasp-acceptance-postgres -p 127.0.0.1:54320:5432 \
  -e POSTGRES_USER=acceptance -e POSTGRES_PASSWORD=acceptance-db-password postgres:16
docker exec grasp-acceptance-mysql mysql -uroot -pacceptance-db-password \
  -e 'SELECT VERSION(), @@SESSION.sql_mode;'
docker exec grasp-acceptance-postgres psql -U acceptance -d postgres -c 'SHOW server_version'
```

Provision one empty database for the Agent matrix and one for each restart test. The restart harness deletes its local volumes between tests, while MySQL and PostgreSQL store their data in the database service. With the test services above, create the three databases once per runner.

```bash
docker exec grasp-acceptance-mysql mysql -uroot -pacceptance-db-password \
  -e 'CREATE DATABASE agent_suite; CREATE DATABASE restart_reattach_suite; CREATE DATABASE restart_onboarding_suite;'
docker exec grasp-acceptance-postgres createdb -U acceptance agent_suite
docker exec grasp-acceptance-postgres createdb -U acceptance restart_reattach_suite
docker exec grasp-acceptance-postgres createdb -U acceptance restart_onboarding_suite
```

Set `acceptance_suite_dsn`, `acceptance_restart_reattach_dsn` and `acceptance_restart_onboarding_dsn` to their respective databases. For example, use `root:acceptance-db-password@tcp(127.0.0.1:33060)/agent_suite?parseTime=true` or `postgres://acceptance:acceptance-db-password@127.0.0.1:54320/restart_reattach_suite?sslmode=disable`. Use empty DSNs for SQLite. Archive the logs and remove both database test containers after the suites.

### Browser

Build the UI for each exact version from its own checkout with `npm ci --no-audit --no-fund` and `npm run build` in `web/`. Install matching Playwright browsers and system dependencies from the repository lockfile. The complete CI browser suite is `npm run test:e2e:ci`. It uses the mock Vite harness, and its result covers the browser UI contract.

```bash
(cd "$release_checkout/web" && npm ci --no-audit --no-fund)
(cd "$release_checkout/web" && npx playwright install --with-deps chromium webkit)
(cd "$release_checkout/web" && npm run test:e2e:ci)
```

For browser evidence against each actual database, pass the exact built UI directories and the web directory with Playwright installed to the upgrade runner. The real browser opens the persisted Run and the public share in both Chromium and WebKit for both server versions, with no mocked network routes.

```bash
python3 scripts/release-acceptance.py \
  --main-ref "$main_commit" --release-ref "$release_commit" \
  --browser-web "$release_checkout/web" \
  --main-web-dist "$main_checkout/web/dist" \
  --release-web-dist "$release_checkout/web/dist" \
  --output "$acceptance_dir/upgrade-browser"
```

Use the lockfile for each browser run. If the two revisions pin different Playwright versions, install and record the version used for the real-backend probe. Attach the original suite results and the per-dialect real-browser logs.

### Agent switching

From the exact release checkout, prepare the existing suite according to [AGENTS.md](../../AGENTS.md) and [the Agent workflow](../../.github/workflows/ci-agent-e2e.yml). Select the complete matrix and the local mock model endpoints. Build the gateway, the release server, the runtime bundle and both sandbox image stages.

```bash
agent_dir=$(mktemp -d)
node --test sandbox-gateway/scripts/mock-agent-model.test.mjs \
  sandbox-gateway/scripts/mock-chat-model.test.mjs \
  sandbox-gateway/scripts/agent-platform-wire-fixture.test.mjs
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover \
  -s sandbox-gateway/scripts -p 'test_agent_switching_test.py'
docker build --build-arg BASE_IMAGE=ubuntu:22.04 --build-arg USE_CN_MIRROR=false \
  -t universal-sandbox:agent-e2e sandbox-gateway/sandbox
docker build --build-arg SANDBOX_IMAGE=universal-sandbox:agent-e2e \
  -f sandbox-gateway/scripts/agent-e2e-sandbox.Dockerfile \
  -t grasp-agent-e2e-sandbox:local sandbox-gateway/scripts
(cd server && go build -o "$agent_dir/grasp" ./cmd/server)
(cd sandbox-gateway/gateway && go build -o "$agent_dir/gateway" ./cmd/server)
./scripts/build-sandbox-runtime.sh "$agent_dir/runtime"
```

Set `acceptance_driver` to `sqlite`, `mysql`, or `postgres`, and set `acceptance_suite_dsn` to the fresh application's connection. Leave it empty for SQLite. MySQL application DSNs need `parseTime=true`. The Agent harness limits the subprocess environment. The fixture launcher passes the database settings and a temporary key for external databases to the real binary, including deployment setup calls.

```bash
install -m 700 scripts/release-acceptance/agent-server.py "$agent_dir/server"
(
  umask 077
  ACCEPTANCE_SUITE_DSN="$acceptance_suite_dsn" python3 - "$agent_dir" "$acceptance_driver" <<'PY'
import base64
import json
import os
from pathlib import Path
import secrets
import sys

directory = Path(sys.argv[1])
settings = {
    "binary": str(directory / "grasp"),
    "driver": sys.argv[2],
    "dsn": os.environ["ACCEPTANCE_SUITE_DSN"],
    "secrets_key": base64.b64encode(secrets.token_bytes(32)).decode("ascii"),
}
with (directory / "database.json").open("x", encoding="utf-8") as output:
    json.dump(settings, output)
PY
)
python3 sandbox-gateway/scripts/test-agent-switching.py \
  --server "$agent_dir/server" --gateway "$agent_dir/gateway" \
  --runtime-bundle "$agent_dir/runtime/sandbox-runtime.tgz" \
  --sandbox-image grasp-agent-e2e-sandbox:local --output "$agent_dir/results"
```

The same Agent runner invokes the independent Codex Fast probe and emits its result separately. Preserve the probe report and the matrix's native-cli and platform-wire reporting. Record an observed #1589 or any other underlying failure as a failed case with logs. Run the remaining dialects.

### Restart and reattach

Build the exact release images with the tags from the restart workflow. The Compose manifest passes `GRASP_DB_DRIVER` and `GRASP_DB_DSN` to the Grasp container. Use the two per-test DSNs and keep the model mock and real sandbox setup active through both tests.

```bash
docker build --build-arg BASE_IMAGE=ubuntu:22.04 --build-arg USE_CN_MIRROR=false \
  -f sandbox-gateway/sandbox/Dockerfile -t universal-sandbox:e2e-restart sandbox-gateway/sandbox
docker build -f sandbox-gateway/Dockerfile -t sandbox-gateway:e2e sandbox-gateway
docker build -f server/Dockerfile -t grasp:e2e .
export GRASP_IMAGE=grasp:e2e SANDBOX_GATEWAY_IMAGE=sandbox-gateway:e2e
export SANDBOX_IMAGE=universal-sandbox:e2e-restart GRASP_RESTART_MODEL_URL=http://127.0.0.1:19117
export GRASP_DB_DRIVER="$acceptance_driver"
mkdir -p e2e-artifacts
node sandbox-gateway/scripts/mock-agent-model.mjs --listen 0.0.0.0 --port 19117 \
  --report-file e2e-artifacts/model-report.json >e2e-artifacts/model.log 2>&1 &
acceptance_mock_pid=$!
trap 'kill "$acceptance_mock_pid" 2>/dev/null || true' EXIT
curl -fsS --retry 30 --retry-connrefused "$GRASP_RESTART_MODEL_URL/health" >/dev/null
(cd server && go test -tags e2ereal ./e2e -run '^TestRestartReattachComposeReadsOnlyStdout$' -v -count=1)
(cd server && GRASP_DB_DSN="$acceptance_restart_reattach_dsn" \
  go test -tags e2ereal ./e2e -run '^TestRestartReattach$' -v -count=1 -timeout 45m)
(cd server && GRASP_DB_DSN="$acceptance_restart_onboarding_dsn" \
  go test -tags e2ereal ./e2e -run '^TestRestartReattachOnboardingContract$' -v -count=1 -timeout 45m)
```

Keep distinct results for the full browser contract, real browser against each database, Agent matrix, Fast probe, and restart tests. Verify the real restart subtests ran and retain the server logs, suite JSON and image tags. A host that cannot access Docker supplies local upgrade evidence and leaves the container suites for the runner.

## Compare gates and metrics

Use the published [M1 baseline](https://github.com/cocofhu/grasp/discussions/1466#discussioncomment-20192783) at `244a010d087c692aefae9c475b5b3999ae4f98fc`. Run the current repository guard on the exact release tested and feed its report into `arch_metrics.py`. This structural snapshot is release commit `31a6d6f6f344a2f71f31ec58f0030149858f17cd` (#1607). The earlier upgrade exercise used `3e34e9135afcef96a08091e32d73240e992d4754`. Use the final release SHA for both sets of evidence in the aggregate PR.

| Measure | M1 baseline | #1607 snapshot |
| --- | ---: | ---: |
| Combined package and file medians per change | 4 / 8 | 3 / 7 |
| Server package and file medians per change | 2 / 7 | 2 / 5 |
| Web package and file medians per change | 4 / 7 | 4 / 6 |
| Non-test Go lines in `internal/services` | 27,663 | 10,883 |
| Archguard layer / domain cycle / table / large package exceptions | 29 / 1 / 126 / 6 | 1 / 0 / 46 / 5 |
| Archguard API width and seam exceptions | Guards added after M1 | 0 / 0 |
| Route exceptions | 342 at first route guard registration | 22 |
| OpenAPI operations | 8 | 328 |
| Cross-module transaction exceptions | Guard added after M1 | 5 at first registration |
| Module store field exceptions | Guard added after M1 | 2 at first registration |

The transaction check now uses `database.WithTx` to determine where a transaction spans modules and checks registration of the app-layer unit of work. The storage field check enforces `database.Handle` in module internals. There are 52 entries in the previously tracked categories and seven entries in the first registration of the two new checks. Record each category against its own baseline. Prove the three schema goldens match, check all 45 registration positions in order, and keep the 350 existing Gin method/path registrations and authorization in the route evidence. [#1607](https://github.com/cocofhu/grasp/pull/1607) · [Guard rules](../../server/internal/archguard) · [Metrics script](../../.github/scripts/arch_metrics.py)

For every actually triggered workflow, compare runtime against the median of the last five successful runs of that workflow on `main`. Record the run URLs, event, head, attempt and delta. Treat 180 seconds as the checkpoint budget. Read `ci-required` for success and leave its aggregate duration out of the comparison. If a workflow is filtered or has fewer than five samples, report that state and cite the same-tree check separately. Report the merged PR first-pass rate using the discussion definition and query all open `refactor-regression` issues at publication. [Maintainer timing decision](https://github.com/cocofhu/grasp/discussions/1466#discussioncomment-20195704)

## Skipped work and independent defects

- Preserve the original #1469 step 3 record for private Artifact tables and schema registration. Record any follow-up that resolves part of it. Preserve the #1474 item 7 skip while the original MySQL Run path prevents the planned three-dialect characterization. [Artifact record](https://github.com/cocofhu/grasp/issues/1469#issuecomment-7469411126) · [Run transaction record](https://github.com/cocofhu/grasp/issues/1474#issuecomment-7518647134)
- Record restored steps with their original evidence and merged PR. #1487's enum block was resolved by the maintainer, and #1491 file storage was repaired and verified under its specific ruling. Object storage and signed direct uploads (#1470) are outside this refactor. [Enum decision](https://github.com/cocofhu/grasp/issues/1487#issuecomment-7466508884) · [File storage decision](https://github.com/cocofhu/grasp/pull/1525#issuecomment-7483575080) · [#1470](https://github.com/cocofhu/grasp/issues/1470)
- Existing product, documentation and dependency findings include image and HTML preview cleanup, Agent ZIP resource budget, image dependencies, Artifact filters, the maximum file-size edge case, concurrent model selection, pagination overflow, Visit status, Agent Studio versions, Preview feedback, strict MySQL Run creation and audit redaction. [#1499](https://github.com/cocofhu/grasp/issues/1499) · [#1500](https://github.com/cocofhu/grasp/issues/1500) · [#1502](https://github.com/cocofhu/grasp/issues/1502) · [#1506](https://github.com/cocofhu/grasp/issues/1506) · [#1516](https://github.com/cocofhu/grasp/issues/1516) · [#1524](https://github.com/cocofhu/grasp/issues/1524) · [#1555](https://github.com/cocofhu/grasp/issues/1555) · [#1556](https://github.com/cocofhu/grasp/issues/1556) · [#1558](https://github.com/cocofhu/grasp/issues/1558) · [#1570](https://github.com/cocofhu/grasp/issues/1570) · [#1579](https://github.com/cocofhu/grasp/issues/1579) · [#1589](https://github.com/cocofhu/grasp/issues/1589) · [#1602](https://github.com/cocofhu/grasp/issues/1602)
- Preserve each flaky test's trace and actual outcome. Known cases include SSH window forwarding, Solo startup and viewport waits, theme teardown, Live variants, desktop clipboard, Preview mounting, device login, fixture timeouts, trace rendering, three-tab refresh, Fast probing and E2B setup. [#1508](https://github.com/cocofhu/grasp/issues/1508) · [#1513](https://github.com/cocofhu/grasp/issues/1513) · [#1517](https://github.com/cocofhu/grasp/issues/1517) · [#1533](https://github.com/cocofhu/grasp/issues/1533) · [#1545](https://github.com/cocofhu/grasp/issues/1545) · [#1566](https://github.com/cocofhu/grasp/issues/1566) · [#1569](https://github.com/cocofhu/grasp/issues/1569) · [#1571](https://github.com/cocofhu/grasp/issues/1571) · [#1576](https://github.com/cocofhu/grasp/issues/1576) · [#1577](https://github.com/cocofhu/grasp/issues/1577) · [#1578](https://github.com/cocofhu/grasp/issues/1578) · [#1581](https://github.com/cocofhu/grasp/issues/1581) · [#1582](https://github.com/cocofhu/grasp/issues/1582) · [#1585](https://github.com/cocofhu/grasp/issues/1585) · [#1586](https://github.com/cocofhu/grasp/issues/1586) · [#1590](https://github.com/cocofhu/grasp/issues/1590) · [#1591](https://github.com/cocofhu/grasp/issues/1591) · [#1598](https://github.com/cocofhu/grasp/issues/1598)
- The Team bootstrap fixture reused a named SQLite database when tests repeated in one process. Separate processes passed on both branches. The local Chromium Codex login test timed out once waiting for the retry control at 1440px. Targeted reruns passed on baseline and candidate, whose 226 production build files were byte-identical. [#1600](https://github.com/cocofhu/grasp/issues/1600) · [#1605](https://github.com/cocofhu/grasp/issues/1605)

Before opening the final review, refresh the actual merge list, per-workflow results, guard counts, known failures and remaining skipped work against the final branch tip. Include the post-merge protection command in the PR so the maintainer can add `pr-policy` to `main` after review. [Delivery contract](https://github.com/cocofhu/grasp/discussions/1466)
