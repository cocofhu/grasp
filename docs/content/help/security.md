---
title: 账号、访问地址与部署安全
navTitle: 账号与安全
description: 配置登录账号与管理员、部署模式、浏览器与沙箱访问地址、页面嵌入和预览链接的安全边界。
section: deploy
order: 14
keywords: [账号, 登录, 安装码, setup-code, 管理员, trusted_proxies, 限流, deployment_mode, production, local-demo, public_advertise, mcp_advertise, frame_ancestors, 嵌入, 安全]
---

## 部署模式 {#deployment-mode}

`server.deployment_mode` / `GRASP_DEPLOYMENT_MODE` 描述这次部署的信任边界。

| 值 | 用于 | 行为 |
| --- | --- | --- |
| `development`，默认 | 源码开发 | 默认值 |
| `local-demo` | `./start.sh` 发布栈 | 只用于本机试用，仅限 loopback |
| `production` | 共享或对外部署 | 必须显式配置凭据加密主密钥；子域名预览要求 HTTPS 且与平台不同根域 |

任何共享、远程或生产部署都要设为 `production`。

## 登录账号 {#accounts}

账号保存在 Grasp 数据库里，网页登录、API 和 SSH 网关用同一套账号。

1. 全新部署用空数据库启动，然后在部署终端签发一次性安装码：

   | 部署方式 | 命令 |
   | --- | --- |
   | `./start.sh` 发布栈 | `./start.sh setup-code` |
   | 源码栈 | `./start.sh dev setup-code` |
   | [Docker](/help/deploy-docker/) | `docker compose … exec -T grasp /app/grasp-server setup-code` |
   | [Kubernetes](/help/deploy-kubernetes/) | `kubectl -n grasp-system exec deployment/grasp -- /app/grasp-server setup-code` |
   | [E2B](/help/deploy-e2b/) | `docker compose … exec -T server /app/grasp-server setup-code` |

2. 在登录页填入安装码、用户名和密码，创建首位管理员。安装码 30 分钟内有效，创建后立即失效。
3. 登录后在「账号」修改密码。管理员在「管理账号」里创建账号、设为管理员或成员、停用和重置密码，至少要保留一名启用的管理员。

- 用户名为 3–32 位英文字母、数字、点、下划线或连字符；密码至少 12 个字符，最多 72 字节。
- `auth.session_ttl` / `GRASP_AUTH_SESSION_TTL` 控制登录有效期，默认 `168h`，也接受 `7d` 这类写法。

### 登录限流 {#rate-limit}

限流窗口为 1 分钟：首次设置、登录和修改密码共用每个来源 IP 的 10 次额度，同一来源对同一账号最多 5 次。

通过反向代理部署时，在 `server.trusted_proxies` / `GRASP_TRUSTED_PROXIES` 填写 Grasp 实际看到的代理 IP 或专用网段，并让代理设置可信的客户端 IP 头；否则代理后的所有用户共用一份额度，多人同时登录会收到 429。Kubernetes 的 Ingress Pod IP 会变，填网段而不是单个 `/32`。直连部署设为 `[]`。修改后重启 Grasp。

### 管理员能做什么 {#admins}

管理员账号额外可以：

- 保存「设置 → 常规」，见[常规设置](/help/settings/)；
- 修改用量统计里的模型单价；
- 执行工作区维护操作；
- 通过 SSH 网关进入任意沙箱。普通账号只能进入自己 Solo 会话的沙箱，开启 `ssh_gateway.admins_only` 后只允许管理员，见[本地 IDE](/help/local-ide/)。

## 访问地址 {#addresses}

| 配置 | 默认 | 用途 |
| --- | --- | --- |
| `server.public_advertise` / `GRASP_PUBLIC_ADVERTISE` | `http://localhost:<port>` | 浏览器访问 Grasp 的地址，用于预览代理链接 |
| `server.mcp_advertise` / `GRASP_MCP_ADVERTISE` | `http://host.docker.internal:<port>` | 沙箱回连 Grasp 的地址，用于下载运行时包和配置包、调用 MCP |

`mcp_advertise` 必须从**沙箱内部**可达，并且指向实际提供 `/mcp/runs/:runId` 的 API 入口，不能填只提供前端页面的域名。网关的数据通道不替代这条路径。沙箱启动后长时间不就绪、Agent 拿不到 grasp-tool 时，先检查这一项。连接方向的全貌见[系统架构](/guide/architecture/#network)。

## 嵌入到其他门户 {#embedding}

默认不允许其他站点用 iframe 嵌入 Grasp 页面。需要嵌入时，在 `server.frame_ancestors` / `GRASP_FRAME_ANCESTORS` 列出允许的来源，用空格或逗号分隔，例如 `https://portal.example.com`。

## 预览与分享链接 {#preview-links}

- 应用预览经 Grasp 的路径代理打开，链接本身就是访问凭证。分享前确认对方可以看到这些内容。
- 启用通配子域名预览时，`preview.expose.subdomain.base_url` 只接受域名，不接受 IP；production 模式要求 HTTPS，并且与平台属于不同的根域，避免预览页读取平台 Cookie。配置方式见[网关与预览](/help/gateway/#preview)。
- 门禁的临时审批链接按创建时选择的权限开放回复、取消、决定或实时预览，可以重新生成或吊销；创建、使用和吊销都会写入审计日志，见[看板、通知、用量与审计](/help/tracking/#audit)。
- 沙箱的 CDP 与 noVNC 没有应用层鉴权，只在容器网络或集群内部可达，用户始终经 Grasp 代理访问桌面。

## 上线前检查 {#checklist}

1. `GRASP_DEPLOYMENT_MODE=production`，首位管理员已用安装码创建，`trusted_proxies` 与实际代理一致。
2. 已配置并备份 `GRASP_SECRETS_KEY`，见[存储与备份](/help/storage/#secrets-key)。
3. Grasp 和网关之间的 API Key 相同且足够随机，网关不对公网开放。
4. `public_advertise` 是 HTTPS 地址，`mcp_advertise` 从沙箱内可达。
5. 8080、8899 等端口只对需要的网络开放；开启 SSH 网关时单独放行它的端口。
