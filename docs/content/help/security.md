---
title: 账号、访问地址与部署安全
navTitle: 账号与安全
description: 配置登录账号与管理员、部署模式、浏览器与沙箱访问地址、页面嵌入和预览链接的安全边界。
section: deploy
order: 14
keywords: [账号, 登录, 安装码, setup-code, 管理员, trusted_proxies, 限流, deployment_mode, production, local-demo, public_advertise, mcp_advertise, frame_ancestors, 嵌入, 安全]
---

## 部署模式 {#deployment-mode}

`server.deployment_mode` / `GRASP_DEPLOYMENT_MODE` 用于声明当前部署的信任边界：

| 值 | 适用场景 | 行为 |
| --- | --- | --- |
| `development`（默认） | 本地源码开发 | 跳过生产级强校验，便于开发调试 |
| `local-demo` | `./start.sh` 发布栈 | 仅限本机 loopback 试用 |
| `production` | 共享或对外部署 | 强制显式配置凭据加密主密钥；子域名预览要求 HTTPS 且与平台分属不同根域 |

任何共享、远程或生产环境部署均应设为 `production`。

## 登录账号 {#accounts}

账号存储于 Grasp 数据库中，网页会话（`/api`）与 SSH 网关共用同一套账号体系。项目按账号管理。同一项目内的会话共用沙箱。若任务来自不同信任边界，请使用不同项目。

1. 全新部署使用空数据库启动，随后在部署终端签发一次性安装码：

   | 部署方式 | 命令 |
   | --- | --- |
   | `./start.sh` 发布栈 | `./start.sh setup-code` |
   | 源码栈 | `./start.sh dev setup-code` |
   | [Docker](/help/deploy-docker/) | `docker compose … exec -T grasp /app/grasp-server setup-code` |
   | [Kubernetes](/help/deploy-kubernetes/) | `kubectl -n grasp-system exec deployment/grasp -- /app/grasp-server setup-code` |
   | [E2B](/help/deploy-e2b/) | `docker compose … exec -T server /app/grasp-server setup-code` |

2. 在登录页填写安装码、用户名与密码以创建首位管理员。安装码 30 分钟内有效，使用后立即失效。
3. 登录后可在「账号」中修改密码。管理员可在「管理账号」中新建账号、分配管理员或成员角色、停用账号或重置密码；系统至少须保留一名启用状态的管理员。

- 用户名长度为 3–32 位，允许英文字母、数字、点、下划线或连字符；密码长度至少 12 个字符，且不超过 72 字节。
- `auth.session_ttl` / `GRASP_AUTH_SESSION_TTL` 控制登录会话有效期，默认 `168h`，亦支持 `7d` 等时长写法。

### 登录限流 {#rate-limit}

限流时间窗为 1 分钟：首次安装设置、登录与密码修改共享每个来源 IP 最多 10 次请求配额，且同一来源对同一账号最多 5 次。

经反向代理部署时，须在 `server.trusted_proxies` / `GRASP_TRUSTED_PROXIES` 中填入 Grasp 实际看到的代理 IP 或内网网段，并确保代理写入可信客户端 IP 头；否则所有经代理进入的用户将共享同一限流配额，多人并发登录时容易触发 `429`。Kubernetes Ingress Pod IP 会随重建变化，请填写网段而非单个 `/32`。无代理直连部署可设为 `[]`。修改后需重启 Grasp。

### 管理员权限 {#admins}

管理员账号额外具备以下权限：

- 保存「设置 → 常规」，见[常规设置](/help/settings/)；
- 维护用量统计中的模型单价；
- 执行工作区维护操作；
- 通过 SSH 网关接入任意沙箱。普通成员仅可进入本人 会话的沙箱；开启 `plugins.ssh-gateway.admins_only` 后仅管理员可接入，见[本地 IDE](/help/local-ide/)。

## 访问地址 {#addresses}

| 配置 | 默认值 | 用途 |
| --- | --- | --- |
| `server.public_advertise` / `GRASP_PUBLIC_ADVERTISE` | `http://localhost:<port>` | 浏览器访问 Grasp 的对外地址，用于生成预览代理链接 |
| `server.mcp_listen` / `GRASP_MCP_LISTEN` | `:8094` | Runner 受限 HTTP 监听，修改后重启 Server |
| `server.mcp_advertise` / `GRASP_MCP_ADVERTISE` | `http://host.docker.internal:8094` | Runner 可达的唯一 HTTP(S) 源地址。留空时使用受限监听端口 |

只向 Runner 开放本池 Gateway 和这个受限入口。跨信任边界时，为受限入口配置独立 HTTPS 域名，将流量转到 `mcp_listen`。地址只含协议、主机和可选端口。浏览器入口、Gateway 控制端口和 Server 的包读取端口对沙箱关闭。更换监听时先准备新入口，再切换下发地址。新地址从下一轮起生效，已开始的轮次保留原地址。

受限入口仅接收 `POST /mcp/sessions/:sessionId` 的工具列表与调用，以及启用产物引用时的 `GET /mcp/sessions/:sessionId/references/:refId`。后者要求 `read_reference` 授权和本会话已附加的产物版本。禁止代理记录 Authorization 头。用不带凭据的 POST 检查监听应得 401，访问 `/api/live` 应得 404。

## 嵌入到其他门户 {#embedding}

默认禁止外部站点通过 iframe 嵌入 Grasp 页面。如需嵌入，请在 `server.frame_ancestors` / `GRASP_FRAME_ANCESTORS` 中列出允许的来源（以空格或逗号分隔，例如 `https://portal.example.com`）。

## 预览与分享链接 {#preview-links}

- 应用预览通过 Grasp 路径代理对外访问，链接本身即具备访问凭证效力，分享前请确认受众范围。
- 启用通配子域名预览时，`preview.expose.subdomain.base_url` 仅接受域名（不接受 IP）；`production` 模式要求使用 HTTPS 且与平台分属不同根域，防止预览页面读取平台 Cookie。配置方法见[网关与预览](/help/gateway/#preview)。
- 在打开预览前核对会话与地址。共用沙箱的应用可能使用不同端口，每个会话单独记录预览选择。
- 沙箱的 CDP 与 noVNC 端口不含应用层鉴权，仅在容器网络或集群内网可达，用户始终通过 Grasp 代理访问远程桌面。

## 上线前检查 {#checklist}

1. `GRASP_DEPLOYMENT_MODE=production`，已通过安装码创建首位管理员，且 `trusted_proxies` 与实际反向代理网段一致。
2. 已配置并异地备份 `GRASP_SECRETS_KEY`，见[存储与备份](/help/storage/#secrets-key)。
3. Grasp 与沙箱网关之间配置了高强度随机共享 API Key，且网关未暴露至公网。
4. `public_advertise` 使用 HTTPS，且 `mcp_advertise` 可从沙箱内部稳定连通。
5. `8080`、`18443` 等端口仅对必要网络放行；若启用 SSH 网关，单独放行其监听端口。
