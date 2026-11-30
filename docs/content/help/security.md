---
title: 账号、访问地址与部署安全
navTitle: 账号与安全
description: 配置登录账号与管理员、部署模式、浏览器与沙箱访问地址、页面嵌入和预览链接的安全边界。
section: deploy
order: 14
keywords: [账号, 登录, auth.users, bcrypt, 管理员, is_admin, deployment_mode, production, local-demo, public_advertise, mcp_advertise, frame_ancestors, 嵌入, 安全]
---

## 部署模式 {#deployment-mode}

`server.deployment_mode` / `GRASP_DEPLOYMENT_MODE` 描述这次部署的信任边界。

| 值 | 用于 | 行为 |
| --- | --- | --- |
| `development`，默认 | 源码开发 | 未配置账号且对外地址不是本机时，启动日志会警告 |
| `local-demo` | `./start.sh` 发布栈 | 只用于本机试用，附带演示管理员账号 |
| `production` | 共享或对外部署 | 必须显式配置凭据加密主密钥；未配置账号时启动日志警告；子域名预览要求 HTTPS 且与平台不同根域 |

任何共享、远程或生产部署都要设为 `production`，并替换演示账号。

## 登录账号 {#accounts}

Grasp 使用静态账号，配置在 `auth.users`，生产环境通过 `GRASP_AUTH_USERS` 注入 JSON 数组。密码只保存 bcrypt 哈希：

```bash
./server/scripts/gen-auth-hash.sh --username admin   # 提示输入密码，输出哈希和可粘贴的片段
```

```json
[
  {"username": "admin", "password_hash": "$2a$10$…", "is_admin": true},
  {"username": "alice", "password_hash": "$2a$10$…"}
]
```

- 哈希属于密钥，放在 Secret 或环境变量里，不要提交到仓库。
- 修改账号后重启服务。配置热加载不会刷新内存里的账号表。
- `auth.session_ttl` / `GRASP_AUTH_SESSION_TTL` 控制登录有效期，默认 `168h`，也接受 `7d` 这类写法。

### 管理员能做什么 {#admins}

`is_admin: true` 的账号额外可以：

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

1. `GRASP_DEPLOYMENT_MODE=production`，演示账号已替换。
2. 已配置并备份 `GRASP_SECRETS_KEY`，见[存储与备份](/help/storage/#secrets-key)。
3. Grasp 和网关之间的 API Key 相同且足够随机，网关不对公网开放。
4. `public_advertise` 是 HTTPS 地址，`mcp_advertise` 从沙箱内可达。
5. 8080、8899 等端口只对需要的网络开放；开启 SSH 网关时单独放行它的端口。
