---
title: Grasp module architecture
navTitle: Module architecture
description: Responsibilities and dependency direction of the web front end, each server layer, sandbox-gateway and the in-sandbox backend, module by module.
section: start
order: 45
keywords: [modules, packages, plugins, plugin.go, conversationops, runtime, sandbox, gateway, driver, backend, ACP, Vue]
---

This page walks through Grasp by code module. For the overall split and connection directions, see [Architecture](/en/guide/architecture/).

## Dependency rules {#rules}

- The server is organized as platform, domain, app (orchestration), entry and composition root layers. Dependencies point downward, and dependencies within a layer are declared in the module's `deps` in its plugin's `architecture.json`. Domain modules own their tables and business rules, app modules run cross-module use cases, and the entry layer parses requests, authenticates and converts protocols. `testkit` is for tests only.
- The server owns dialogue state. The front end draws what `turnqueue` pushes and rebuilds from the server after reconnecting; pages do not guess turn outcomes.
- The sandbox backend is layered too: `handler` holds no queue, `service` does not know CLI protocols, and a new agent transport only touches `provider`.

Cross-module transactions belong in app-layer units of work registered in `architecture.json`. Module stores use `database.Handle` to access the caller's transaction. The guard identifies participating modules from table types passed to GORM methods, table struct literals, GORM `Table` names, and calls that pass the transaction or a `database.WithTx` context to another module. Reading fields from a caller-supplied record does not add a participant. The check has two blind spots. It does not expand helpers in the same module or parse table names in `Exec` or `Raw` SQL.

The root `architecture.json` defines global policy. Each plugin's `architecture.json` defines its module directories, allowed dependencies and route prefixes. Packages inherit the nearest module's `dir`. A `packages` override applies to one exact package. The schema provider that registers a model determines table ownership. `serverschema.Tables` collects them at startup. The architecture checks verify the declaring package and reject gateway imports, including indirect paths, from every domain package and from queue operations, model selection, references and handoff. The session and sandbox adapters supply the runtime operations these packages need.

### HTTP contracts {#http-contract}

Register routes in OpenAPI and declare their owning prefix in the module manifest. The route test compares method and path pairs, applies the longest matching prefix, and rejects prefixes that own no operation. JSON snapshots cover WebSocket and SSE messages.

### Capability seams {#seams}

A module can use a seam for a capability with multiple implementations. The **definition** declares interfaces, DTOs, and error codes. Capability methods take `context.Context` first and use the same transport-neutral types as a module's `api` package. Each **provider** has its own implementation package and depends only on its definition and platform packages. A **consumer** depends only on the definition and calls the capability through its interface.

The definition provides a `Registry` keyed by a named string type. Call `Registry.Register` explicitly from an ordinary function in the composition root or the owning module's `module.go`. Providers are linked at build time. The guard reports registration from `init()`. Select a provider using the existing configuration and defaults, or wire it explicitly when the capability has no selection setting. The guard resolves direct references to `Registry.Register` by Go type and reports references in `init()` or package initializers.

In `architecture.json`, the `seams` object maps each seam name to `definition`, `providers`, and `config`. Seam package directories are relative to the repository root. Use `config` for the existing selection key. The definition's ownership identifies the owning module. Archguard check 8 verifies provider dependencies, limits imports of providers to the composition root and owning module, and checks registration locations.

Read `SEAM.md` in the definition package for provider and consumer locations, configuration, contract cases, and the steps to add a provider. Each provider calls `<seam>test.RunContractTests(t, newProvider)`. A separate test verifies that every registered name is covered. For capabilities still being migrated, use the current locations in the table below. See the [SEAM.md template](https://github.com/cocofhu/grasp/blob/main/docs/dev/seam-template.md) and [minimal formatter example](https://github.com/cocofhu/grasp/blob/main/internal/archguard/testdata/seam/internal/formatter/api/SEAM.md).

## Web front end {#web}

The main application in `web/` uses Vue 3, Vue Router, Pinia, vue-i18n and ECharts. Plugins keep components and tests under `plugins/<name>/web/`. The TypeScript project in `plugins/tsconfig.json` inherits the Web configuration and uses dependencies from `web/node_modules/`.

| Directory | Responsibility |
| --- | --- |
| `src/data/` | Static data for navigation and MCP presets |
| `src/router/` | Registers page routes. Embedded previews use short-lived tickets bound to the signed-in session |
| `src/locales/` | `zh-CN` and `en` copy |

## Server {#server}

The Go service uses Gin for HTTP and GORM for data access. The [full profile](https://github.com/cocofhu/grasp/blob/main/profiles/full.yaml) selects 19 plugins at build time. Each plugin has a `README.md`, a `plugin.yaml` manifest, an `architecture.json` module map and a `plugin.go` entry point.

`cmd/gen-plugins` reads the selected plugins and parts, checks the types of each plugin's `Inputs` and `Outputs`, and generates calls to `Register` in dependency order. `cmd/grasp` runs those calls. For example, Preview handles app registrations from MCP, browser addresses and feedback. The HTTP proxy reads the same registrations. Each plugin constructs its own internal services.

### Entry and access {#server-entry}

The tables below use paths relative to `plugins/`. A plugin can contain several modules. Its `architecture.json` assigns each module to a layer.

| Directory | Responsibility |
| --- | --- |
| `http/router`, `http/handlers` | Register API, WebSocket, sandbox proxy and preview routes, validate preview requests and rewrite responses |
| `web` | Mount the Web application and static files and configure allowed frame ancestors |
| `page-harness` | Supply the picker, annotations and floating chat through an HTTP extension point. Basic previews work without this plugin |
| `ssh-gateway/ssh` | Accept local IDE connections, select a sandbox by the `sbx-<id>` user name and authenticate registered keys |
| `desktop-browser/browser` | Open Browser (CDP) and Desktop (picture and sound) streams through the same pool Gateway for one desktop launch. Reconnect to an existing ordinary page |

### Orchestration and sessions {#server-orchestration}

| Directory | Responsibility |
| --- | --- |
| `agent-loop/execution/session` | Create and recover sessions and manage running chat processes |
| `agent-loop/execution/selection` | Validate the next model, reasoning effort and service tier |
| `agent-loop/execution/references`, `agent-loop/execution/handoff` | Pin authorized references for a turn, check grants and commit a target session and its first task atomically |
| `agent-loop/chatcmd`, `agent-loop/history` | Process chat commands and query conversation history |
| `conversation/queue` | Track pending turns, a single worker, cancellation and receipts, and restore client state after reconnection |
| `redis` | Provide optional cross-node notifications. The queue reads the authoritative state from the database |
| `sandbox/manager`, `sandbox/runtime` | Allocate and reclaim sandboxes, manage recovery points and prepare launch configuration, prompts and credentials |
| `mcp/host` | Issue a tool endpoint and token for each session, verify grants and invoke tools from selected plugins |
| `reference` | Resolve and pin @ references from the selected conversation, GitHub and artifact sources within the caller's scope |
| `conversation/platformstatus`, `agent/onboarding` | Query platform status and set up the initial installation and default assistant |

### Domain modules {#server-domain}

| Directory | Responsibility |
| --- | --- |
| `identity` | Own accounts, authentication, installation settings, audit and embedded preview tickets |
| `usage` | Own the token ledger, S3 reports, startup replay, usage analytics, event pages and model pricing. Usage types live in `usage/api/tokens` |
| `agent` | Manage the agent catalog, model routing, credentials and tool grants. `agent/api/tool` defines tool declarations and invocation types |
| `projects` | Manage repository settings, projects and multi-repository workspaces. `projects/workspaces/api/worktree` defines checkout, validation, merge, removal and snapshot operations |
| `conversation/records` | Persist conversations and messages. `api/message`, `api/sessionstate`, `api/chatref` and `api/attachments` define contracts for messages, session state, references and attachments |
| `sandbox/records` | Store sandbox state, capacity, bindings and logs |
| `workspace-changes` | Save Git baselines and snapshots and compare files across sessions in one workspace |
| `artifact`, `preview` | Manage artifact versions and delivery, and handle app registrations, preview addresses and issue reports |

### Platform services {#server-foundation}

| Directory | Responsibility |
| --- | --- |
| `code-hosting` | Match GitHub and GitLab repositories to credentials and provide Git reference types and a GitHub client |
| `storage/database` | Open PostgreSQL or MySQL and initialize and verify the schema |
| `storage/filestore`, `storage/blob`, `storage/objectstore` | Store content-addressed files, attachments and archives. Reading a `blob:{id}` reference still requires authorization |
| `agent/catalog/api/clicatalog`, `agent/opencodecatalog` | Provide coding tool and model catalogs |
| `agent/credentials/api` | Expose credential encryption, environment variable mappings and the Codex sign-in client |

The root `kernel/` supplies registration, lifecycle, scope, configuration helpers, generic errors and localization. The host in `cmd/grasp/` owns deployment configuration, logging and schema assembly. Root `internal/` contains build tools, checks and test support. Plugins own their domain types, settings, codes and translations. An `internal/` directory inside a plugin limits access to implementation packages.

### Sandbox and workspace {#server-sandbox}

Paths in this table are relative to the Gateway client in `plugins/sandbox/gateway`. The ACP frame processor lives in `plugins/agent-loop/internal/acpchunk`.

| File | Role |
| --- | --- |
| `manager.go`, `project_inputs.go`, `repository_env.go` | Allocate project resources through Gateway and prepare bootstrap bundles and repository settings |
| `gateway.go`, `gateway_connections.go`, `inventory.go` | Resolve Gateway pools and track the completeness of each inventory. Existing sandboxes retain their pool when the default changes |
| `gateway_bridge.go` | Keep a loopback listener only for Session. Retire connections when their launch ends |
| `desktop.go` | Open fixed services for the authorized pool, instance and launch. Discovery and WebSocket upgrade each use a Browser stream. Discovery supplies only the browser path |
| `acp/` | WSP/1 session client that starts turns, steers messages into a running turn, reattaches to in-flight turns after a restart, and detects dropped connections and unresponsive agents |
| `ssh.go`, `runtime_bundle.go` | Open SSH sessions and load bundles for newly created or cold-recreated sandboxes |
| `confighome/`, `inject_bundle.go` | Builds the selected CLI's configuration home (MCP, rules, skills and more) and publishes it as a short-lived bundle injected at sandbox start |
| `workspace_archive.go` | Streams workspace archives and restores as gzip tar, excluding regenerable dependency and cache directories |
| `idle_activity.go`, `memory_trim.go` | Tells whether a model turn is still running in the sandbox, for idle reclaim; returns idle memory on E2B |
| `worktree.go`, `script_stream.go` | Manage project checkouts and script streams. Workspace Changes captures and compares Git snapshots |

### Commands {#server-commands}

| Command | Purpose |
| --- | --- |
| `cmd/grasp` | Assemble selected plugins and run the main service |
| `cmd/doctor` | Health check, used by the release stack's container health check |
| `cmd/gen-errcodes` | Generates Go error codes and the Web manifest from each plugin’s `errors.yaml` |
| `cmd/gen-configdoc` | Generates `docs/reference/CONFIGURATION.md` from the configuration definitions; CI checks it is in sync |
| `cmd/gen-codingtools` | Generates server, front-end and sandbox data from `plugins/agent/codingtools/` |
| `cmd/gen-plugins` | Generates server and front-end registration code from a product profile in `profiles/` |
| `cmd/acpsmoke` | Manual smoke test for the sandbox ACP client |

## Where new behavior goes {#where-new-behavior-goes}

| Change | Where to put it |
| --- | --- |
| Add a table or field | Update the owning plugin's module. Register tables through the schema provider declared in `schemas`, update snapshots and ask a maintainer for the `schema-change` label. |
| Add an HTTP operation | Update the owning handler and `plugins/<name>/openapi/paths/<module>.yaml`. |
| Add a cross-module atomic operation | Register the app-layer unit of work under `unitsOfWork` in the root `architecture.json`. |
| Add a coding tool | Add one description in `plugins/agent/codingtools/`, a hand-written `clicatalog.Backend` constant, a logo and translations. Add an adapter for a different transport and update the sandbox image as installation requires. Cover the tool in the Agent E2E matrix. [Coding tool launcher](https://github.com/cocofhu/grasp/blob/main/plugins/sandbox/manager/launch.go) |
| Add a built-in tool | Declare the tool in the owning plugin’s `plugin.yaml`, implement `Bind` in `tools/`, register the `mcp-tools` provider and regenerate the wiring. [Built-in tools SEAM.md](https://github.com/cocofhu/grasp/blob/main/plugins/mcp/api/SEAM.md) |
| Add an @ reference source | Add the source under `plugins/reference/parts/` and `plugins/reference/web/parts/` and enable the part in the plugin and product manifests. [Reference sources SEAM.md](https://github.com/cocofhu/grasp/blob/main/plugins/reference/api/SEAM.md) |
| Add a feature-level plugin | Add `README.md`, `plugin.go`, `plugin.yaml` and `architecture.json` under `plugins/<name>/`, update the product profiles and run `go run ./cmd/gen-plugins`. [Feature plugin guide](https://github.com/cocofhu/grasp/blob/main/docs/dev/feature-plugins.md) |
| Add file storage | Register a provider for artifacts and other payloads through the file storage seam. `blob.Store` stores attachments. [File storage SEAM.md](https://github.com/cocofhu/grasp/blob/main/plugins/storage/filestore/api/SEAM.md) |
| Add a sandbox provider | Implement `driver.Driver` in the Gateway module. Keep the Server and Runtime protocols shared across drivers. |
| Add a preview exposure strategy | Register the provider in `plugins/preview/module.go`. [Preview exposure SEAM.md](https://github.com/cocofhu/grasp/blob/main/plugins/preview/internal/address/SEAM.md) |
| Add a code hosting provider | Register the provider, credential key and delivery instructions in `plugins/code-hosting/hosts/module.go`. [Code hosting SEAM.md](https://github.com/cocofhu/grasp/blob/main/plugins/code-hosting/api/SEAM.md) |
| Add a chat command | Use `plugins/agent-loop/chatcmd`. |
| Add an API error | Declare the code and kind in `plugins/<name>/errors.yaml`, run `go run ./cmd/gen-errcodes` and supply both translations in the plugin’s `locales/{en,zh-CN}.json`. |
| Define a fixed set of values | Declare a named type with `//grasp:enum` in the owning plugin. See item 8 in `AGENTS.md`. |

A plugin that contributes pages, menus or conversation panels sets `web: true` and declares them in its own `web/plugin.ts`. The build selects these entries from the product profile. The root `web/` project provides Vue, layout, navigation guards and dependencies. The Go plugin in `plugins/web/` serves the built application.

## sandbox-gateway {#gateway}

The code lives in `sandbox-gateway/gateway/`: a separate Go service, also built on Gin and GORM. Each deployment loads one driver.

| Package | Responsibility |
| --- | --- |
| `api` | Authenticate HTTP lifecycle requests from Server with the pool key |
| `service` | Reconcile sandboxes at startup and use the selected driver to create, stop, resume, reinstall or delete them |
| `driver` | The `Driver` interface (create, start, stop, destroy, reinstall, get and more) with `docker`, `kubernetes` and `e2b` implementations, plus `fake` for tests |
| `store`, `database`, `models` | Sandbox records and creation specs. PostgreSQL by default, with MySQL also supported |
| `config` | Configuration file, environment variables, resource defaults and validation |

See [Gateway options](/en/help/gateway-reference/) and the [Gateway control API](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/gateway/docs/API.md).

## In-sandbox backend and runtime {#sandbox}

`sandbox-gateway/sandbox/cmd/backend` starts project services and connects the Runner to the pool Gateway.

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
| `desktop` | Desktop-image mode detection, app catalog, control state, launcher and desktop MCP |
| `vncws` | The desktop image's WebSocket front on `6080`, relaying VNC frames and audio |

Startup scripts live in `scripts/`. `grasp-bootstrap.sh` is baked into the image and downloads and installs the runtime bundle; `startup.sh`, `services.sh`, `vnc-preview.sh` and the rest ship in the bundle and inject configuration, clone repositories and start and stop services. For how the image and bundle split, see [Architecture](/en/guide/architecture/#runtime-bundle).
