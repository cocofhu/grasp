---
title: 用本地 IDE 连接沙箱
navTitle: 本地 IDE
description: 启用 SSH 网关，登记公钥并从桌面 IDE 或终端连接。
section: use
order: 60
keywords: [SSH, Remote-SSH, IDE, 2222, 公钥]
---

开启内置 SSH 网关后，可使用本地 VS Code、Cursor（Remote-SSH）或任意终端直接连接沙箱；E2B、Docker 与 Kubernetes 后端均采用同一接入方式。本机只需安装 IDE 与系统自带的 OpenSSH 客户端，无需额外组件。

![动画：本地 IDE 用 sbx-<沙箱 ID> 连接 SSH 网关，网关校验登记的公钥后以 root 连入沙箱 sshd。](/assets/help/video/ssh-zh.mp4)

SSH 用户名用于定位目标沙箱：`sbx-<沙箱 ID>`。网关使用你在 Grasp 中登记的公钥完成鉴权，再以 `root` 身份接入沙箱。公钥仅保存在 Grasp 服务端，不会写入沙箱内部；删除公钥后，使用该密钥的活动连接会立即断开。

## 管理员：开启网关 {#admin}

| 配置 | 环境变量 | 说明 |
| --- | --- | --- |
| `ssh_gateway.enabled` | `GRASP_SSH_GATEWAY_ENABLED` | 设为 `true` 开启，默认关闭 |
| `ssh_gateway.listen` | `GRASP_SSH_GATEWAY_LISTEN` | 监听地址，默认 `:2222` |
| `ssh_gateway.public_host` | `GRASP_SSH_GATEWAY_PUBLIC_HOST` | 用户连接的主机名；留空则沿用浏览器访问 Grasp 的主机名 |
| `ssh_gateway.public_port` | `GRASP_SSH_GATEWAY_PUBLIC_PORT` | 用户连接的端口；经过端口映射或负载均衡改写端口时需显式指定 |
| `ssh_gateway.host_key_path` | `GRASP_SSH_GATEWAY_HOST_KEY_PATH` | 网关主机私钥路径，首次启动自动生成 |
| `ssh_gateway.max_conns` / `ssh_gateway.max_conns_per_sandbox` | `GRASP_SSH_GATEWAY_MAX_CONNS` / `GRASP_SSH_GATEWAY_MAX_CONNS_PER_SANDBOX` | 全局 / 单沙箱连接上限，默认 `200` / `10` |
| `ssh_gateway.admins_only` | `GRASP_SSH_GATEWAY_ADMINS_ONLY` | 仅允许管理员账号连接 |

部署注意事项：

- **放行 TCP 端口**：Docker Compose 示例采用主机网络，在防火墙放行监听端口即可。Kubernetes Ingress 仅转发 HTTP 流量，需额外创建 `LoadBalancer` 或 `NodePort` 类型的 Service（参考 `sandbox-gateway/deploy/k8s/stack.example.yaml` 末尾的 `grasp-ssh` 示例）。若企业网络仅放行 443 端口，该端口可能无法直连。
- **持久化主机私钥**：所有沙箱共用同一把网关主机密钥，沙箱重建或 E2B 恢复后客户端不会触发「主机密钥已变更」告警。私钥文件必须存放在持久卷（示例中位于 `/data`），多副本部署时需跨副本共享，否则重新部署后客户端将反复报错。
- **仅在启动时读取配置**：修改以上参数后需重启 Grasp 服务。

## 安全说明 {#security}

- 个人 Solo 会话和会话执行的工作流运行发起人可以连接自己的沙箱。通过 API Key 启动时，发起人为密钥创建者。管理员可连接任意沙箱，工作流会话的 SSH 连接会记入该运行的审计日志。沙箱不存在与无权访问返回相同的错误提示。会话删除或转移、账号移除时，已有连接会在 1 分钟内断开。删除公钥时连接立即中断。开启 `admins_only` 后仅管理员可接入。
- 网关会终结并重新建立 SSH 连接，因此可见会话明文。由于平台本身已持有各沙箱的 `root` 权限，整体安全边界未发生扩大。
- 仅接受公钥认证。同一来源 IP 在 5 分钟内连续认证失败 20 次将被暂时限流拒绝；未完成认证的握手连接单独计数（全局上限 64、单来源上限 8），不占用已认证连接配额。
- 不支持远程端口转发（`-R`）、Agent 转发与 X11 转发；本地端口转发（`-L`）、SFTP 及 VS Code / Cursor 所需的远程通道均可正常使用。
- 网关重启会导致现有连接断开，IDE 客户端会自动重连。

## 用户：第一次连接 {#first-connection}

1. 若本机尚无密钥，先生成一对密钥：`ssh-keygen -t ed25519`。
2. 在左下角账号菜单打开「SSH 公钥」，粘贴 `~/.ssh/id_ed25519.pub` 的内容（支持 ed25519、ECDSA 以及不少于 2048 位的 RSA）。
3. 进入 Solo 会话，点击右上角信息图标并打开「SSH 连接」，选择本地 IDE。菜单支持 VS Code、Cursor、CodeBuddy、CodeBuddy 中国版、Trae、Trae 中国版、Antigravity 与 Codex；选定后入口将记住上次使用的 IDE。
4. 浏览器会提示拉起桌面应用，IDE 首次连接时也会确认是否打开远程目录，均确认即可。IDE 会自动连接 `sbx-12@grasp.example.com:2222` 并打开 `/root/workspace`，无需手动修改 `~/.ssh/config`。

| IDE | 打开方式 |
| --- | --- |
| VS Code | 需预先安装 Remote - SSH 扩展 |
| Cursor | 首次使用时按提示安装 Cursor 的 Remote SSH 扩展 |
| CodeBuddy / Trae | 内置 Remote-SSH；国际版与中国版为独立客户端，菜单分别列出 |
| Antigravity / Codex | 通过各自客户端的 Remote-SSH 链接直接打开 `/root/workspace` |

菜单底部的「SSH 连接信息」会展示用户名、主机、端口、项目目录及可直接执行的命令（如 `ssh -p 2222 sbx-12@grasp.example.com`）。若希望通过 `ssh grasp` 等简短别名登录，可将弹窗中的可选配置追加至 `~/.ssh/config`：

```
Host grasp
  HostName grasp.example.com
  Port 2222
  ServerAliveInterval 30
```

同一台电脑可同时连接多个沙箱，每个沙箱对应一个独立窗口。

## 连接与沙箱状态 {#sandbox-state}

- **已暂停的 E2B 沙箱**会在建立 SSH 连接时自动唤醒，耗时约数十秒。VS Code 默认连接超时为 15 秒，如遇超时请将 `remote.SSH.connectTimeout` 调高至 `60`。
- **手动停止或已关闭的会话**不会由 SSH 自动唤醒，终端会提示原因（如「会话已手动停止，请先恢复」），需先在 Grasp 界面恢复会话再连接。
- **活跃连接会暂停空闲计时**：只要存在本地 IDE 连接，E2B 沙箱便会保持运行与内存状态，「自动暂停」状态行会显示「计时已暂停」及当前连接数；最后一个连接断开后重新开始计时。
- 沙箱信息面板展示环境类型、自动暂停倒计时与最近保存时间，并提供「保存并停止」「唤醒」「恢复」及「保持运行」开关；展开「基本信息」可查看最近模型活动与工作目录。

## 资源占用 {#resources}

VS Code / Cursor 会在沙箱内启动远程服务端进程，约占用 0.5–1.5 GB 内存（JetBrains 系约 2–4 GB）；使用小规格沙箱模板时需注意避免与 Agent 争抢内存。Docker / Kubernetes 沙箱停止后，`~/.vscode-server` 与 `~/.cursor-server` 不包含在工作区归档内，下次连接时会自动重新下载。
