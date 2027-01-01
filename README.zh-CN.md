<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/media/logo-dark.svg">
  <img src="docs/media/logo-light.svg" alt="Grasp" width="420" />
</picture>

<h3>从一句需求，到可供审查的拉取请求。</h3>

<p>自托管编程助手工作区。通过侧聊协作修改文件，或在不同分支上尝试多种方案。</p>

[![Release](https://img.shields.io/github/v/release/cocofhu/grasp?style=flat-square)](https://github.com/cocofhu/grasp/releases)
[![License](https://img.shields.io/github/license/cocofhu/grasp?style=flat-square)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white)](go.mod)
[![Vue](https://img.shields.io/badge/Vue-3-42b883?style=flat-square&logo=vue.js&logoColor=white)](web/package.json)
[![Self-hosted](https://img.shields.io/badge/self--hosted-Docker%20%C2%B7%20K8s%20%C2%B7%20E2B-526ce8?style=flat-square&logo=docker&logoColor=white)](#部署)
[![Stars](https://img.shields.io/github/stars/cocofhu/grasp?style=flat-square&color=f59e0b)](https://github.com/cocofhu/grasp/stargazers)

[![CI Server](https://github.com/cocofhu/grasp/actions/workflows/ci-server.yml/badge.svg)](https://github.com/cocofhu/grasp/actions/workflows/ci-server.yml)
[![CI Web](https://github.com/cocofhu/grasp/actions/workflows/ci-web.yml/badge.svg)](https://github.com/cocofhu/grasp/actions/workflows/ci-web.yml)
[![CI Sandbox](https://github.com/cocofhu/grasp/actions/workflows/ci-sandbox.yml/badge.svg)](https://github.com/cocofhu/grasp/actions/workflows/ci-sandbox.yml)
[![CI Gateway](https://github.com/cocofhu/grasp/actions/workflows/ci-gateway.yml/badge.svg)](https://github.com/cocofhu/grasp/actions/workflows/ci-gateway.yml)

<a href="https://trendshift.io/repositories/95319" target="_blank"><img src="https://trendshift.io/api/badge/trendshift/repositories/95319/daily?language=Go" alt="cocofhu/grasp | Trendshift" width="250" height="55"/></a>

[English](README.md) · **简体中文**

[项目站](https://www.approving-ai.com/) ·
[两种工作方式](#两种工作方式) ·
[快速开始](#快速开始) ·
[侧聊协作](#侧聊协作) ·
[功能一览](#功能一览) ·
[常见问题](#常见问题) ·
[文档](#文档)

</div>

**Grasp** 把编程助手、终端、预览和代码放在同一个项目中。在首页新建项目即可开始对话，Git 仓库可选。

## 两种工作方式

| 任务 | 选择 | 结果 |
| --- | --- | --- |
| 让测试助手检查刚改的文件 | 当前工作区 | 直接看到尚未提交的改动。并发编辑同一文件可能互相覆盖。 |
| 比较两种实现 | 新建工作区 | 每个仓库使用独立 Git 工作树。默认从 `main` 创建并自动命名新分支，也可逐仓指定。 |

在首页、任务页或侧聊中发送首条消息后，页面立即显示消息和附件，后台继续准备会话。准备期间可以点「新需求」另写一条，原会话创建完成后不会打断输入。如果创建失败，可以在输入框为空时取回原草稿重试。要接着聊，点击任务页「继续对话」下的会话。

同一项目的会话共用一个沙箱。任务的第一个会话使用默认工作区。之后从任务页新建会话，会复制默认工作区，保留已暂存、未暂存和未被忽略的未跟踪文件。左侧按任务列出每个工作区的主会话。关闭会话会保留文件。详见[任务和工作区](docs/content/guide/workspaces.md)。

## 快速开始

环境要求：**Linux** 主机，已安装 Git、Docker 和 Docker Compose（服务使用 host 网络模式）。

> [!WARNING]
> 首次启动使用空的 PostgreSQL 数据目录和独立 S3 前缀。启动时自动初始化两个数据库。
>
> 单机和集群都需要 Server Redis。`./start.sh` 和 `./start.sh dev` 默认启动独立的 Redis。手动部署时，请在初始化前给所有 Server 副本设置指向同一 Redis 库的 `GRASP_REDIS_URL`。Gateway 单独配置 `SBGW_REDIS_URL`。

```bash
git clone https://github.com/cocofhu/grasp.git
cd grasp
./start.sh -d
```

`./start.sh` 默认使用 `6.0.0-rc.1` 版 Grasp、Gateway 和沙箱镜像。Gateway 在首次使用时拉取沙箱镜像。开发时需要前端热更新可用 `./start.sh dev -d`。两种启动方式都会在 `127.0.0.1:15432` 启动 PostgreSQL 16，为 Grasp 和 Gateway 分别建库。未配置外部 S3 时还会启动 MinIO。启动后可访问以下地址。

| | |
| --- | --- |
| Web UI / API | <http://localhost:8080> |
| API 健康检查 | <http://localhost:8080/api/health> |
| Gateway | `docker compose -f compose.release.yaml exec gateway curl -q -fsS --noproxy '*' http://127.0.0.1:8090/readyz` |

可运行 `./start.sh pull` 提前拉取三个镜像。更换版本时，在 `.env` 中一起指定配套的 `GRASP_IMAGE`、`SANDBOX_GATEWAY_IMAGE` 和 `SANDBOX_IMAGE`。如需从当前代码构建并启动，留空这三项并运行 `GRASP_BUILD_LOCAL=1 ./start.sh -d`。重启时保留 `.env` 和 `.localdata/`。

> [!IMPORTANT]
> 全新安装请使用空数据库和空数据目录。启动后执行 `./start.sh setup-code`，在网页登录页使用安装码创建首位管理员。源码栈使用 `./start.sh dev -d` 启动，再运行 `./start.sh dev setup-code`。

### 发送第一条消息

1. 用 `./start.sh setup-code` 获取安装码，创建首个管理员账户。
2. 在设置中保存工具登录凭据或模型 API 账号，创建模型组并为助手选择它。
3. 在首页新建或选择项目，选好助手和模型，输入任务并发送。如需使用 Git，先在「设置 → 仓库」中登记仓库，再在创建项目时选择它。私有仓库还需配置凭据。

## 侧聊协作

点击主会话右上角的聊天图标，在卡片中选择已有聊天或「新建聊天」，即可打开右侧栏。主会话和侧聊共享文件与产物，各自保留历史、助手、模型、凭据和队列。

若要让助手调度侧聊，请在 Agent Studio 按需开启[侧聊工具](docs/content/help/grasp-tool.md)。四项权限默认关闭。主会话可用 `create_session` 新建空侧聊，用 `list_sessions` 查状态，用 `send_message` 发文字，再用 `get_messages` 轮询结果。侧聊可以读取主会话已发布的文字，完成后不会向主会话回发消息或触发新一轮。

## 功能一览

- 在终端、IDE、浏览器预览和对话之间切换，核对逐仓差异并选择合并目标。
- 查看共享产物，以及各会话的消息和模型用量。网络中断时先按请求编号查回执。
- 通过 `/new` 建立新上下文，使用 `/compact` 明确要求压缩上下文，或用 `/skill` 选择技能。

## 系统架构

网页通过 HTTP 和 WebSocket 连接 Go 服务。项目服务管理目录和 Git 工作树。Gateway 负责分配与恢复环境，Runner 连接本池 Gateway提供项目服务。聊天服务为每个助手会话建立单独的连接和令牌。详见[架构](docs/content/guide/architecture.md)。

[插件与目录结构](docs/dev/feature-plugins.md) · [单机与集群运行指南](deploy/README.md)

## 部署

| 方式 | 指南 |
| --- | --- |
| **Docker** | [Docker 部署指南](sandbox-gateway/deploy/docker/README.md)：生产 Compose 覆盖、鉴权、沙箱回连与备份 |
| **Kubernetes** | [Kubernetes 部署指南及示例](sandbox-gateway/deploy/k8s/README.md)：命名空间、RBAC、Secret、PVC、Service 和 Ingress。Server 调用内部 Gateway 服务，Runner 通过 WSS 连接本池 Gateway |
| **E2B** | [E2B 部署指南](sandbox-gateway/deploy/e2b/README.md)，使用独立的 `compose.e2b.yaml`，连接 E2B Cloud 或兼容的自托管控制面。需要预制环境模板和持久化 Gateway 状态，预览走 Grasp 路径代理，无需独立泛域名 |

<details>
<summary><b>生产环境检查清单</b></summary>

<br>

- API Key 与 Git 凭据只在平台凭据设置中配置，切勿提交到代码仓库。
- 通过 digest 固定镜像版本，参见 [Release images and smoke](CONTRIBUTING.md#release-images-and-smoke)。
- 使用反向代理时保留原始 Host 请求头及非默认端口（nginx 设置见 [SECURITY.md](SECURITY.md)）。登录与预览抽屉的来源校验会使用它。
- 工作区页面默认禁止被 iframe 嵌入。需要嵌入门户时，把门户来源写进 `GRASP_FRAME_ANCESTORS`，详见 [docs/reference/CONFIGURATION.md](docs/reference/CONFIGURATION.md)。
- 成套备份两个 PostgreSQL 数据库、S3 安装前缀和部署密钥。保管好发布版 `.localdata/` 或开发版 `.devdata/` 下的 `postgres/` 和 `postgres.env`。`./start.sh` 默认在 `.localdata/object-store` 保存 MinIO 数据，在 `.localdata/secrets` 准备只读挂载的密钥。

</details>

## 常见问题

**第一次使用需要仓库吗？** 配置好编码工具的凭据和模型后，可以直接新建一个不带仓库的项目开始对话。需要独立分支时，再把仓库加入项目。

**关闭会话会删除文件吗？** 关闭会话保留工作区和分支。多个助手共享文件系统，请将互相信任的任务放在同一项目。远程部署请参阅 [SECURITY.md](SECURITY.md)。

## 文档

| 我想… | 从这里开始 |
| --- | --- |
| 了解核心概念、跑起来 | [核心概念](docs/content/guide/concepts.md) · [快速开始](docs/content/guide/quick-start.md) |
| 配置 Grasp 和沙箱 | [配置与默认值](CONFIGURATION.md) · [完整环境变量表](docs/reference/CONFIGURATION.md) |
| 了解沙箱生命周期和 Gateway | [沙箱生命周期](docs/content/help/sandbox-lifecycle.md) · [Gateway 契约](GATEWAY.md) |
| 开发后端 | [后端说明](deploy/grasp/README.md) |
| 获取帮助、关注版本 | [支持渠道](SUPPORT.md) · [更新日志](CHANGELOG.md) · [安全策略](SECURITY.md) |

## 参与贡献

欢迎提交 Issue 和 Pull Request：分享使用场景、报告问题，或改进工作区、Agent 和界面。提交前请阅读 [CONTRIBUTING.md](CONTRIBUTING.md)、[AGENTS.md](AGENTS.md) 和 [行为准则](CODE_OF_CONDUCT.md)，各模块的 lint、单元测试与 E2E 命令详见其中。

## 许可证

[MIT](LICENSE) © 2026 cocofhu
