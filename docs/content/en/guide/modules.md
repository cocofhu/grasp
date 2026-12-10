---
title: Grasp module architecture
navTitle: Module architecture
description: Responsibilities and dependency direction of the web front end, each server layer, sandbox-gateway and the in-sandbox backend, module by module.
section: start
order: 45
keywords: [modules, packages, server/internal, engine, runtime, sandbox, gateway, driver, backend, ACP, Vue]
---

This page walks through Grasp by code module. For the overall split and connection directions, see [Architecture](/en/guide/architecture/). The diagram runs left to right from the web front end through the four server layers to sandbox-gateway and the in-sandbox backend. Solid lines show calls and dependencies; the dashed line shows sandboxes calling back to the control plane.

![Grasp module architecture: web/src calls the server entry layer over HTTP. server/internal is layered top to bottom as entry and access, orchestration and sessions, sandbox and workspace, and data and foundation. The sandbox layer calls the sandbox-gateway api, service, driver and store, and reaches the in-sandbox router, handler, service, agents, provider and acp chain over WSP/1 and SSH, which drives the agent CLI. Sandboxes call back to the orchestration layer's MCP.](/assets/help/modules-en.svg)

## Dependency rules {#rules}

- The server is organized as platform, domain, app (orchestration), entry and composition root layers. Dependencies point downward, and dependencies within a layer are declared in the module's `deps` in `server/modules/<module>.json`. Domain modules own their tables and business rules, app modules run cross-module use cases, and the entry layer parses requests, authenticates and converts protocols. `testkit` is for tests only.
- Node types are defined once, in Go, by `nodereg`. `cmd/gen-nodereg` generates `web/src/data/nodeManifest.generated.json`, and the canvas reads that manifest instead of a second copy.
- The server owns dialogue state. The front end draws what `chatsession` pushes and rebuilds from the server after reconnecting; pages do not guess turn outcomes.
- The sandbox backend is layered too: `handler` holds no queue, `service` does not know CLI protocols, and a new agent transport only touches `provider`.

Cross-module transactions belong in app-layer units of work registered in `server/architecture.json`. Module stores use `database.Handle` to access the caller's transaction. The guard identifies participating modules from table types passed to GORM methods, table struct literals, GORM `Table` names, and calls that pass the transaction or a `database.WithTx` context to another module. Reading fields from a caller-supplied record does not add a participant. The check has two blind spots. It does not expand helpers in the same module or parse table names in `Exec` or `Raw` SQL.

Guards check these boundaries; the compiler does not. Three gaps remain, and new code should not copy them:

- Calls into another module should go through its `api` package, but some existing code still imports other modules' implementation packages.
- `database.Handle.Connection()` returns the raw handle outside the caller's transaction and still has existing callers. Use `Handle.For(ctx)` to join a transaction.
- `api` types are designed to be transport-neutral, but no test yet verifies that they round-trip through JSON.

### HTTP contracts {#http-contract}

Modules can declare HTTP path prefixes in the optional `routes` field of `server/modules/<module>.json`. For example, the artifact module owns `/api/artifacts` and `/api/runs/:id/artifacts`. The route guard matches whole path segments and uses the longest matching prefix to assign each registered route to one module. Use that module name as the operation's tag in `server/openapi/paths/<module>.yaml` (named after the module) and write Gin parameters such as `:id` as `{id}`.

Document new routes in OpenAPI when registering them. When documenting existing routes during a module migration, remove their entries from `server/internal/router/route_allowlist.json`. JSON snapshots cover WebSocket frames and SSE events.

### Capability seams {#seams}

A module can use a seam for a capability with multiple implementations. The **definition** declares interfaces, DTOs, and error codes. Capability methods take `context.Context` first and use the same transport-neutral types as a module's `api` package. Each **provider** has its own implementation package and depends only on its definition and platform packages. A **consumer** depends only on the definition and calls the capability through its interface.

The definition provides a `Registry` keyed by a named string type. Call `Registry.Register` explicitly from an ordinary function in the composition root or the owning module's `module.go`. Providers are linked at build time. The guard reports registration from `init()`. Select a provider using the existing configuration and defaults, or wire it explicitly when the capability has no selection setting. The guard resolves direct references to `Registry.Register` by Go type and reports references in `init()` or package initializers.

In `server/architecture.json`, the `seams` object maps each seam name to `definition`, `providers`, and `config`. Package directories are relative to `server/`. Use `config` for the existing selection key. The definition's ownership identifies the owning module. Archguard check 8 verifies provider dependencies, limits imports of providers to the composition root and owning module, and checks registration locations.

Read `SEAM.md` in the definition package for provider and consumer locations, configuration, contract cases, and the steps to add a provider. Each provider calls `<seam>test.RunContractTests(t, newProvider)`. A separate test verifies that every registered name is covered. For capabilities still being migrated, use the current locations in the table below. See the [SEAM.md template](https://github.com/cocofhu/grasp/blob/main/docs/dev/seam-template.md) and [minimal formatter example](https://github.com/cocofhu/grasp/blob/main/server/internal/archguard/testdata/seam/internal/formatter/api/SEAM.md).

## Web front end {#web}

The code lives in `web/`, built with Vue 3, Vue Router, Pinia, vue-i18n, Vue Flow and ECharts.

| Directory | Responsibility |
| --- | --- |
| `src/views/` | Pages behind each route: home, Solo, workflow list and editor, run detail and live view, gate inbox, artifacts, Agent Studio, sandbox console, token analytics, settings, plus public approval pages and embedded views |
| `src/components/` | Components by domain, such as `canvas` (workflow canvas), `run`, `solo`, `chat`, `agent`, `sandbox`, `changes`, `settings`, `shell` (frame and navigation) and shared `ui` |
| `src/lib/` | Non-view logic: `api` wraps backend requests; `run`, `inbox`, `chat`, `solo`, `agent`, `workspace` and others hold state and transforms per domain; `composables` holds reusable composition functions |
| `src/data/` | Static data such as the node manifest, sidebar and settings navigation, and MCP presets |
| `src/liveoverlay/`, `src/pagecontrol/` | Scripts injected into app previews: the live-variant overlay and the executor that runs agent page operations once the user allows it |
| `src/router/` | Route table. Public approval pages and embedded views are marked as not requiring a login |
| `src/locales/` | `zh-CN` and `en` copy |

## Server {#server}

The code lives in `server/`: a Go service using Gin for HTTP and GORM for data access. Code under `server/internal/` is organized into the four layers below.

### Entry and access {#server-entry}

| Package | Responsibility |
| --- | --- |
| `router` | Registers every HTTP route: the `/api` session API, the external `/v1` API, `/mcp/runs/:runId`, sandbox proxies and public approval routes |
| `handlers` | REST and WebSocket handlers that bind services and the workflow engine to HTTP. Response shapes mirror the front-end types |
| `auth`, `auth/apikey` | Database accounts, installation codes and server-side sessions; workflow API key authentication for `/v1` |
| `gateshare` | Public share links for gates: permission presets (reply, cancel, decide, live), one-time nonces, preview tickets and public event streams |
| `embed` | Credentials for the preview-page chat drawer: short-lived, single-use tickets redeemable only from the Grasp origin for a session bound to one run node |
| `sshgateway` | SSH entry for local IDEs. The `sbx-<id>` user name selects the sandbox and registered public keys authenticate |
| `browser` | Sandbox desktop preview: dials the sandbox CDP (`9222`) for pick and navigate, and streams websockify (`6080`) to the UI through noVNC |
| `previewexpose` | Decides per gateway connection how app previews reach browsers: direct, wildcard-subdomain reverse proxy, or off |
| `pagebridge` | Relays agent page operations to the preview drawer the user opened and carries results back. Commands only go to the user who started that turn |

### Orchestration and sessions {#server-orchestration}

| Package | Responsibility |
| --- | --- |
| `engine` | Workflow finite-state machine: runs nodes, evaluates `when` guards, persists each node's execution and the run trace, and rolls back to a checkpoint with error context on failure |
| `nodereg` | Single source of truth for node types and agent artifact schemas: how each node executes, how each artifact renders, and which artifacts carry a pass/fail verdict |
| `chatsession` | Controller shared by every agent conversation: one queue of pending turns, a single worker, cancellation, and the control frames clients use to rebuild dialogue state after reconnecting. A browser disconnect never fails a turn |
| `handoff` | Hands a saved dialogue to a new agent session after a lost native session, an invalid resume pointer or a compacted context. Bounded by a token budget; whatever does not fit is named explicitly |
| `chatcmd` | Platform agent chat commands |
| `runtime` | Runs agent nodes: picks the backend from the agent's `acpBackend`; all backends share one ACP execution path |
| `sandboxops` | Connects Runtime's workflow sandbox operations to the Sandbox service and reads live or archived sandbox logs |
| `modelrouting` | Tool-independent model connections and bindings. It does not store secrets or run CLIs |
| `clicatalog`, `opencodecatalog`, `codexoauth` | Model selection helpers: common model lists per CLI, the OpenCode catalog from models.dev, and ChatGPT sign-in and refresh for Codex |
| `mcp` | The built-in `grasp-tool` MCP server. Each run or session gets its own endpoint and token, and every read and write stays inside that run's namespace |

### Sandbox and workspace {#server-sandbox}

| Package | Responsibility |
| --- | --- |
| `sandboxgw` | Gateway, WSP and SSH clients for the server; see the next table |
| `workspacechanges` | Read-only view of Solo and run workspaces behind the Changes panel's branches, line counts and per-file diffs |
| `solobackup` | Workspace archive storage for stopped sandboxes: an S3-compatible bucket when configured, otherwise a local directory |

The gateway client lives in `internal/sandboxgw`.

| File | Role |
| --- | --- |
| `manager.go` | `Manager` creates and destroys sandboxes through sandbox-gateway and defines sandbox specs, repositories and Git credentials |
| `gateway.go`, `gateway_connections.go` | Gateway client and named connections. Existing sandbox IDs record their connection, so changing the default gateway leaves them bound where they were |
| `gateway_bridge.go` | Local listeners for the `gateway` transport, so existing HTTP, WebSocket and SSH callers reach sandboxes over the gateway's v2 channel |
| `acp/` | WSP/1 session client that starts turns, steers messages into a running turn, reattaches to in-flight turns after a restart, and detects dropped connections and unresponsive agents |
| `ssh.go`, `runtime_ensure.go` | SSH connections; checks the runtime bundle version of running sandboxes and pushes updates, restarting services as needed |
| `confighome/`, `inject_bundle.go` | Builds the selected CLI's configuration home (MCP, rules, skills and more) and publishes it as a short-lived bundle injected at sandbox start |
| `workspace_archive.go` | Streams workspace archives and restores as gzip tar, excluding regenerable dependency and cache directories |
| `idle_activity.go`, `memory_trim.go` | Tells whether a model turn is still running in the sandbox, for idle reclaim; returns idle memory on E2B |
| `reprime.go` | Re-initializes a running shared sandbox for a new spec |

### Data and foundation {#server-foundation}

| Package | Responsibility |
| --- | --- |
| `services` | Query and persistence helpers between handlers, the database, and the engine, organized by domain (sandboxes, Solo, workflows, and related areas) |
| `models` | GORM data models: agent profiles, workflow graphs, dialogues, artifact delivery, gate share links, model connections, SSH keys, token usage and more |
| `database` | Opens the configured database (SQLite, MySQL or PostgreSQL), runs migrations and seeds the single workspace |
| `filestore`, `blob` | File storage outside the database. `filestore` owns content-addressed references; `blob` stores attachments behind `blob:{id}` references. A reference is never an authorization credential |
| `crypto`, `envauth` | Encrypted credential storage keyed by `security.secrets_key`; the credential environment variable names for each coding tool |
| `tokenledger` | Append-only token usage ledger read by analytics, the board and the top bar |
| `config` | Single YAML configuration file with hot reload. Precedence: environment, then file, then code defaults |
| `logging`, `shutdown`, `textutil`, `version` | Single-line JSON logs; drain state for Kubernetes SIGTERM; redaction and truncation; the version string |

### Commands {#server-commands}

| Command | Purpose |
| --- | --- |
| `cmd/server` | Main service |
| `cmd/doctor` | Health check, used by the release stack's container health check |
| `cmd/migrate-files` | Moves legacy file payloads out of the database and verifies them; resumable |
| `cmd/gen-configdoc` | Generates `CONFIGURATION.md` from the configuration definitions; CI checks it is in sync |
| `cmd/gen-nodereg` | Generates the front-end node manifest from `nodereg` |
| `cmd/gen-codingtools` | Generates server, front-end and sandbox data from `codingtools/` |
| `cmd/gen-plugins` | Generates the server and front-end registration code from the feature selection |
| `cmd/acpsmoke` | Manual smoke test for the sandbox ACP client |

## Where new behavior goes {#where-new-behavior-goes}

| Change | Where to put it |
| --- | --- |
| Add a coding tool | Add one description in `codingtools/`, a hand-written `modelrouting.Backend` constant, a logo and translations. Add an adapter for a different transport and update the sandbox image as installation requires. Cover the tool in the Agent E2E matrix. [Agent backend adapters SEAM.md](https://github.com/cocofhu/grasp/blob/main/server/internal/runtime/api/SEAM.md) |
| Add a node type | Put the specification and executor in `nodereg/provider` and register it in `nodereg/module.go`. Generate the front-end manifest with `cmd/gen-nodereg`. [Node types SEAM.md](https://github.com/cocofhu/grasp/blob/main/server/internal/nodereg/api/SEAM.md) |
| Add a built-in tool | Wire the tool in its domain provider through `mcp/module.go`. [Built-in tools SEAM.md](https://github.com/cocofhu/grasp/blob/main/server/internal/mcp/toolreg/api/SEAM.md) |
| Add an @ reference source | Register the source in `plugins/reference/server/module.go` and `plugins/reference/web/source/index.ts`. [Reference sources SEAM.md](https://github.com/cocofhu/grasp/blob/main/server/internal/reference/api/SEAM.md) |
| Add a feature-level plugin | Give the feature a directory and `plugin.yaml` under `plugins/`, update `plugins.yaml`, and regenerate the registries. [Feature plugin guide](https://github.com/cocofhu/grasp/blob/main/docs/dev/feature-plugins.md) |
| Add file storage | Register a provider for artifacts and other payloads through the file storage seam. `blob.Store` stores attachments. [File storage SEAM.md](https://github.com/cocofhu/grasp/blob/main/server/internal/filestore/api/SEAM.md) |
| Add a sandbox provider | See the [seam conventions](#seams). Implement the existing gateway contract in an adapter gateway or implement `driver.Driver` in the separate gateway Go module. |
| Add a preview exposure strategy | Register the provider in `previewexpose/module.go`. [Preview exposure SEAM.md](https://github.com/cocofhu/grasp/blob/main/server/internal/previewexpose/api/SEAM.md) |
| Add a code hosting provider | Register the provider, credential key and delivery instructions in `codehosting/module.go`. [Code hosting SEAM.md](https://github.com/cocofhu/grasp/blob/main/server/internal/codehosting/api/SEAM.md) |

## sandbox-gateway {#gateway}

The code lives in `sandbox-gateway/gateway/`: a separate Go service, also built on Gin and GORM. Each deployment loads one driver.

| Package | Responsibility |
| --- | --- |
| `api` | Routes, bearer-key middleware and handlers. `connect.go` implements the authenticated v2 TCP data channel |
| `service` | Sandbox lifecycle: create, stop, start, reinstall and destroy. Reconciles existing sandboxes on startup and resolves current endpoints for each data connection instead of trusting stored addresses |
| `driver` | The `Driver` interface (create, start, stop, destroy, reinstall, get and more) with `docker`, `kubernetes` and `e2b` implementations, plus `fake` for tests |
| `store`, `database`, `models` | Sandbox records and creation specs. SQLite by default, with MySQL and PostgreSQL supported |
| `config` | Configuration file, environment variables, resource defaults and validation |

For settings, see [Gateway options](/en/help/gateway-reference/); for the interface, see the [Sandbox Gateway API](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/gateway/docs/API.md).

## In-sandbox backend and runtime {#sandbox}

The code lives in `sandbox-gateway/sandbox/`. Its Go programs ship with the runtime bundle. `cmd/backend` is the ACP bridge listening on `8765`, `cmd/preview-inject` is the HTML injection process for direct previews, and `cmd/desktop` serves the desktop image.

The `backend` call chain, top to bottom:

| Package | Responsibility |
| --- | --- |
| `router` | Registers routes, static assets and middleware; handles startup and graceful shutdown |
| `handler` | HTTP and WebSocket adapter: parses requests, calls `service`, writes responses |
| `service` | Application layer: turn queue, broadcast, permission requests and user timeline |
| `agents` | Resolves the active coding tool from `AGENT_PROVIDER`; the only place that selection happens |
| `provider` | Transport-neutral agent session abstraction: long-running CLIs use JSON-RPC over stdio, others start a process per turn and resume |
| `acp` | ACP communication with the agent process, terminals and built-in handlers |

Supporting packages:

| Package | Responsibility |
| --- | --- |
| `auth` | Session password and login cookie |
| `previewinject` | Rewrites preview HTML to load the pick script without changing the app |
| `desktop` | Desktop-image mode detection, app catalog, control state, launcher and desktop MCP |
| `vncws` | The desktop image's WebSocket front on `6080`, relaying VNC frames and audio |

Startup scripts live in `scripts/`. `grasp-bootstrap.sh` is baked into the image and downloads and installs the runtime bundle; `startup.sh`, `services.sh`, `vnc-preview.sh` and the rest ship in the bundle and inject configuration, clone repositories and start and stop services. For how the image and bundle split, see [Architecture](/en/guide/architecture/#runtime-bundle).
