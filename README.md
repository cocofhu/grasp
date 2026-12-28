<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/media/logo-dark.svg">
  <img src="docs/media/logo-light.svg" alt="Grasp" width="420" />
</picture>

<h3>From a task description to a pull request ready for review.</h3>

<p>A self-hosted workspace for coding Agents. Share changes, branch when needed and authorize Agents to hand off work.</p>

[![Release](https://img.shields.io/github/v/release/cocofhu/grasp?style=flat-square)](https://github.com/cocofhu/grasp/releases)
[![License](https://img.shields.io/github/license/cocofhu/grasp?style=flat-square)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white)](go.mod)
[![Vue](https://img.shields.io/badge/Vue-3-42b883?style=flat-square&logo=vue.js&logoColor=white)](web/package.json)
[![Self-hosted](https://img.shields.io/badge/self--hosted-Docker%20%C2%B7%20K8s%20%C2%B7%20E2B-526ce8?style=flat-square&logo=docker&logoColor=white)](#deployment)
[![Stars](https://img.shields.io/github/stars/cocofhu/grasp?style=flat-square&color=f59e0b)](https://github.com/cocofhu/grasp/stargazers)

[![CI Server](https://github.com/cocofhu/grasp/actions/workflows/ci-server.yml/badge.svg)](https://github.com/cocofhu/grasp/actions/workflows/ci-server.yml)
[![CI Web](https://github.com/cocofhu/grasp/actions/workflows/ci-web.yml/badge.svg)](https://github.com/cocofhu/grasp/actions/workflows/ci-web.yml)
[![CI Sandbox](https://github.com/cocofhu/grasp/actions/workflows/ci-sandbox.yml/badge.svg)](https://github.com/cocofhu/grasp/actions/workflows/ci-sandbox.yml)
[![CI Gateway](https://github.com/cocofhu/grasp/actions/workflows/ci-gateway.yml/badge.svg)](https://github.com/cocofhu/grasp/actions/workflows/ci-gateway.yml)

<a href="https://trendshift.io/repositories/95319" target="_blank"><img src="https://trendshift.io/api/badge/trendshift/repositories/95319/daily?language=Go" alt="cocofhu/grasp | Trendshift" width="250" height="55"/></a>

**English** · [简体中文](README.zh-CN.md)

[Website](https://www.approving-ai.com/) ·
[Two ways to work](#two-ways-to-work) ·
[Quick start](#quick-start) ·
[Handoff](#handoff) ·
[Features](#features) ·
[FAQ](#faq) ·
[Docs](#documentation)

</div>

**Grasp** brings coding Agents, terminals, previews and code together in a project. Create a project on the home page to start chatting. Git repositories are optional.

## Two ways to work

| Task | Location | Result |
| --- | --- | --- |
| Ask another Agent to check uncommitted work | Current workspace | Both Agents see the files immediately. Concurrent edits to the same file can overwrite each other. |
| Compare two implementations | New workspace | Each selected repository gets a separate Git worktree. Branches start from `main` by default and receive a unique name. You can override both per repository. |

Each project runs in a shared sandbox. A new task starts in its own directory. Chats in that task share files by default and keep separate messages, models, tools, cancellation and usage. Choose **Isolated** to copy the current files for a parallel review. Git snapshots include staged changes, unstaged edits and untracked files outside the ignore rules. Closing a chat keeps its files. See [Tasks and workspaces](docs/content/en/guide/workspaces.md).

## Quick start

Requirements: a **Linux** host with Git, Docker and Docker Compose (services use host networking).

> [!WARNING]
> Use an empty PostgreSQL data directory and a dedicated S3 prefix. The stack initializes both application databases on first start.
>
> Server Redis is required for both single-node and clustered deployments. `./start.sh` and `./start.sh dev` start a private Redis automatically. For manual deployment set `GRASP_REDIS_URL` to the same Redis database on every replica before initialization. Keep the Gateway’s `SBGW_REDIS_URL` separate.

```bash
git clone https://github.com/cocofhu/grasp.git
cd grasp
./start.sh -d
```

The first start builds Grasp, Gateway and the sandbox together from this checkout. Use `./start.sh dev -d` for the development server with hot reload. Both modes run PostgreSQL 16 on `127.0.0.1:15432` and use separate databases for Grasp and Gateway. They start MinIO unless you configure external S3. Once it is up, use these endpoints.

| | |
| --- | --- |
| Web UI / API | <http://localhost:8080> |
| API health | <http://localhost:8080/api/health> |
| Gateway | `docker compose -f compose.release.yaml exec gateway curl -q -fsS --noproxy '*' http://127.0.0.1:8090/readyz` |

Use `./start.sh build` to build the images in advance. To run a prebuilt release, set `GRASP_IMAGE`, `SANDBOX_GATEWAY_IMAGE` and `SANDBOX_IMAGE` together in `.env` to matching image references. With these settings, `./start.sh pull` also fetches the sandbox before first use. Keep `.env` and `.localdata/` across restarts.

### Send a first message

1. Use `./start.sh setup-code` and create the first administrator account.
2. Save a tool credential or model API account, create a model configuration and select it for an Agent.
3. Create or select a project on the home page, then choose an Agent and model. Write a task and send it. To work with Git, register the repository in Settings → Repositories and choose it when creating a project. Private repositories also need a credential.

## Handoff

A conversation you start manually opens blank. The optional `list_handoff_targets` grant lets an agent find other eligible chats you own in the project by title and session ID. `agent_handoff` queues an explicit task in one of those chats or starts a new chat by agent name. Creating a workspace also requires `workspace_create`. Including specific artifact versions created by the sender requires `share_artifact`. Open the notification to view the conversation or stop the task. The source conversation stays available without waiting. Transcripts, terminal output, attachments and results are never forwarded automatically.

## Features

- Use the terminal, IDE, preview and chat together. Inspect each repository’s changes and choose its merge destination.
- Track artifacts, messages and model usage per conversation. Delivery receipts support recovery after a disconnect.
- Use `/new` for a fresh context, `/compact` for an explicit context summary or `/skill` to select a skill.

## Architecture

The web app connects to the Go server over HTTP and WebSocket. The project service manages directories and Git worktrees. The Gateway allocates and restores sandboxes. Each Runner connects to its pool Gateway for project services. Each conversation gets a distinct chat connection and tool token. See [Architecture](docs/content/en/guide/architecture.md).

[Compiled plugins and package layout](docs/dev/feature-plugins.md) · [Single-node and clustered deployment guide](deploy/README.md)

## Deployment

| Target | Guide |
| --- | --- |
| **Docker** | [Docker deployment](sandbox-gateway/deploy/docker/README.md): production Compose overrides, authentication, sandbox callbacks, backups |
| **Kubernetes** | [Kubernetes guide and manifests](sandbox-gateway/deploy/k8s/README.md): namespaces, RBAC, Secrets, PVCs, services, ingress. Server calls a private Gateway Service. The Runner connects to its pool Gateway over WSS |
| **E2B** | [E2B deployment](sandbox-gateway/deploy/e2b/README.md) with `compose.e2b.yaml`, for E2B Cloud or a compatible self-hosted control plane. Needs prepared environment templates and persistent Gateway state |

<details>
<summary><b>Production checklist</b></summary>

<br>

- Store API keys and Git credentials only in the installation credentials settings; never commit them.
- Pin images by digest; see [Release images and smoke](CONTRIBUTING.md#release-images-and-smoke).
- Behind a reverse proxy, preserve the original `Host` header including a non-default port (nginx: `proxy_set_header Host $http_host`). Share links and the origin check for signed-in requests depend on it. See [SECURITY.md](SECURITY.md).
- Workspace pages refuse iframe embedding. To embed them in a portal, list its origin in `GRASP_FRAME_ANCESTORS`; see [docs/reference/CONFIGURATION.md](docs/reference/CONFIGURATION.md).
- Back up SQL, the entire S3 installation prefix, gateway data and deployment secrets together. Preserve `postgres/` and `postgres.env` under `.localdata/` for releases or `.devdata/` for development. The default local stack keeps MinIO data in `.localdata/object-store` and mounted keys in `.localdata/secrets`.

</details>

## FAQ

**Do I need a repository?** Create a project without a repository and choose an Agent with a configured model and tool credential. Add repositories to a project when you need Git branches.

**Does closing a chat delete my files?** The workspace and branches remain. Put only mutually trusted tasks in one project since the filesystem is shared. For remote deployments read [SECURITY.md](SECURITY.md).

## Documentation

| I want to… | Start here |
| --- | --- |
| Understand the concepts and get running | [Concepts](docs/content/en/guide/concepts.md) · [Quick start](docs/content/en/guide/quick-start.md) |
| Configure Grasp and sandboxes | [Configuration and defaults (中文)](CONFIGURATION.md) · [Environment reference](docs/reference/CONFIGURATION.md) |
| Understand the sandbox lifecycle and gateway | [Sandbox lifecycle](docs/content/en/help/sandbox-lifecycle.md) · [Gateway contract](GATEWAY.md) |
| Work on the server | [Server README](deploy/grasp/README.md) |
| Get help or follow releases | [Support](SUPPORT.md) · [Changelog](CHANGELOG.md) · [Security](SECURITY.md) |

## Contributing

Issues and pull requests are welcome: share a use case, report a bug, or improve workspaces, agents and the UI. Read [CONTRIBUTING.md](CONTRIBUTING.md), [AGENTS.md](AGENTS.md) and the [Code of Conduct](CODE_OF_CONDUCT.md) for lint, test and E2E commands before submitting changes.

## License

[MIT](LICENSE) © 2026 cocofhu
