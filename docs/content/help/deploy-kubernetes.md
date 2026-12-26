---
title: 用 Kubernetes 部署
navTitle: Kubernetes 部署
description: 在 Kubernetes 集群中部署 Grasp 与沙箱网关，在独立命名空间运行沙箱，涵盖 RBAC、密钥、入口、网络策略与验证。
section: deploy
order: 17
keywords: [Kubernetes, K8s, kubectl, RBAC, ServiceAccount, PVC, StorageClass, Ingress, NetworkPolicy, 命名空间, 部署]
---

![动画：改好 stack.example.yaml，先 apply RBAC 并用 kubectl auth can-i 核对，再部署控制面并等待 rollout；控制面在 grasp-system，网关用 ServiceAccount 在 grasp-sandboxes 创建沙箱 Pod 和 PVC；最后逐项验收。](/assets/help/video/deploy-k8s-zh.mp4)

`grasp-system` 运行 Grasp、Runner 和单副本 PostgreSQL 16 StatefulSet。Grasp 和 Runner 使用独立的数据库与账号。沙箱运行在 `grasp-sandboxes`，按需配置 Ingress。单实例数据库不提供高可用。

| 文件 | 用途 |
| --- | --- |
| `rbac.example.yaml` | 两个命名空间、ServiceAccount 与最小作用域 RBAC |
| `stack.example.yaml` | PostgreSQL StatefulSet 和内部 Service、Server 与 Runner 的配置和 Deployment，以及指向 Server 的 `grasp` 和 `grasp-links` 两个 Service |
| `ingress.example.yaml` | 可选 HTTPS 入口（需集群已有 Ingress Controller 与证书） |

## 部署前确认 {#before}

> 首次安装使用空白的 PostgreSQL 数据卷和专用沙箱命名空间。

```bash
kubectl get nodes -L kubernetes.io/arch
kubectl get storageclass
kubectl get ingressclass
```

- 发布镜像仅提供 Linux amd64 架构；沙箱 Pod 未设置 `nodeSelector`，可调度沙箱的节点均须为 amd64。
- 需要支持 `ReadWriteOnce` 的 StorageClass，供 PostgreSQL 数据卷与每个沙箱 PVC 使用。
- 沙箱以 `privileged` 容器运行，`grasp-sandboxes` 的 Pod Security 标签与准入策略必须放行特权容器；该隔离级别不适用于互不信任的多租户场景。
- 若使用私有镜像仓库，需在两个命名空间分别创建拉取 Secret（无法跨命名空间引用），并将沙箱侧 Secret 名填入网关的 `kubernetes.imagePullSecret`。

## 1. 调整清单 {#manifests}

```bash
grasp_k8s_dir="$HOME/.config/grasp-k8s"
install -d -m 700 "$grasp_k8s_dir"
cp sandbox-gateway/deploy/k8s/*.example.yaml "$grasp_k8s_dir/"
```

替换域名、IngressClass、镜像 digest、StorageClass 与容量参数。`stack.example.yaml` 中的关键字段如下：

| 配置 | 示例值与含义 |
| --- | --- |
| `server.public_advertise` | `https://grasp.example.com`，浏览器访问 Grasp 的入口 |
| `server.mcp_advertise` | `http://grasp.grasp-system.svc.cluster.local:8080`，沙箱 Pod 回连 Grasp 的集群内地址 |
| `server.trusted_proxies` | `192.0.2.0/24` 为占位值，需替换为 Ingress Controller Pod 连接 Grasp 所在的网段（Pod IP 会变化，勿填单个 `/32`）；无代理直连填 `[]` |
| `sandbox.runners[0].id` | `cluster` |
| `sandbox.runners[0].control_url` | `http://sandbox-gateway:8090` |
| `sandbox.runners[0].api_key_env` | `GRASP_RUNNER_SECRET` |
| `GRASP_RUNNER_SERVERS` | Grasp 的 HTTPS 入口，允许 Runtime 连接路径升级为 WebSocket |

镜像与资源规格统一在网关侧配置：`kubernetes.image` 及 `kubernetes.resources.default/max`（默认 `2` CPU / `4096` MiB / `25` GiB，上限 `8` CPU / `16384` MiB / `500` GiB）。Grasp 侧不配置镜像，且 `sandbox_memory_mb: 0` 跟随网关配置。

## 2. 先建权限，再建密钥 {#rbac}

```bash
kubectl apply -f "$grasp_k8s_dir/rbac.example.yaml"
kubectl auth can-i create deployments.apps -n grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
kubectl auth can-i get pods --subresource=log -n grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
kubectl auth can-i get secrets -n grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
kubectl auth can-i delete pods -n grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
```

每条检查都应返回 `yes`。Runner 在专用的 `grasp-sandboxes` 命名空间内管理 Deployment、Secret 和 PVC，读取 Pod 状态和日志，并在释放资源时删除残留 Pod。读取单个 Secret 用于确认清理结果。集群级权限仅用于读取和修正该命名空间的标签。请将其他服务的密钥放在不同的命名空间。

以下命令为新部署生成密钥。恢复同一版本的备份时，请使用备份中原有的加密主密钥。

```bash
(
  set -eC
  umask 077
  openssl rand -hex 32 | tr -d '\n' > "$grasp_k8s_dir/runner-secret"
  openssl rand -base64 32 | tr -d '\n' > "$grasp_k8s_dir/secrets-key"
)
```

确认密钥文件不含末尾换行符后创建 Secret：

先创建 S3 桶，在仓库外的 `$grasp_k8s_dir/s3.env` 中填写 `GRASP_STORAGE_S3_BUCKET`、`GRASP_STORAGE_S3_ACCESS_KEY_ID` 和 `GRASP_STORAGE_S3_SECRET_ACCESS_KEY`，按需配置端点、区域和路径式寻址。限制文件访问权限，并允许 Grasp Pod 访问对象存储。备份数据库时保留同一安装的完整 S3 前缀及两把 SSH 私钥。首次启动时，PostgreSQL 从 `grasp-postgres-init` 初始化空卷，创建 `grasp` 和 `grasp_gateway`。请保管 `postgres.env`。仅修改 Secret 无法更新库内密码。

准备供 Gateway 协调使用的 Redis。在部署目录创建仅管理员可读的 `gateway.env`，填写 `SBGW_REDIS_URL` 和通过 `openssl rand -base64 32` 一次性生成的固定 `SBGW_STATE_KEY`。限制内部 Gateway Service 仅供 Server 访问。

```bash
bash deploy/postgres/credentials.sh "$grasp_k8s_dir/postgres.env"
kubectl -n grasp-system create secret generic gateway-state --from-env-file="$grasp_k8s_dir/gateway.env"
kubectl -n grasp-system create secret generic grasp-postgres --from-env-file="$grasp_k8s_dir/postgres.env"
kubectl -n grasp-system create configmap grasp-postgres-init --from-file=10-grasp.sql=deploy/postgres/init.sql
ssh-keygen -q -t ed25519 -N '' -f "$grasp_k8s_dir/sandbox"
ssh-keygen -q -t ed25519 -N '' -f "$grasp_k8s_dir/gateway"
kubectl -n grasp-system create secret generic grasp-object-store \
  --from-env-file="$grasp_k8s_dir/s3.env"
kubectl -n grasp-system create secret generic grasp-secrets \
  --from-file=runner-secret="$grasp_k8s_dir/runner-secret" \
  --from-file=secrets-key="$grasp_k8s_dir/secrets-key" \
  --from-file=sandbox="$grasp_k8s_dir/sandbox" \
  --from-file=gateway="$grasp_k8s_dir/gateway"
```

## 3. 部署控制面与入口 {#deploy}

先准备 TLS 和 DNS，将 `GRASP_RUNNER_SERVERS` 设置为 Ingress 的 HTTPS 地址。Runtime 通过 `grasp-links` 回连。

```bash
kubectl apply --dry-run=server -f "$grasp_k8s_dir/stack.example.yaml"
kubectl apply -f "$grasp_k8s_dir/stack.example.yaml"
kubectl apply -f "$grasp_k8s_dir/ingress.example.yaml"
kubectl -n grasp-system rollout status statefulset/grasp-postgres --timeout=5m
kubectl -n grasp-system rollout status deployment/sandbox-gateway --timeout=5m
kubectl -n grasp-system rollout status deployment/grasp --timeout=5m
curl --fail --silent https://grasp.example.com/api/health
```

Grasp 就绪后签发一次性安装码，在登录页创建首位管理员（30 分钟内有效）：

```bash
kubectl -n grasp-system exec deployment/grasp -- /app/grasp-server setup-code
```

全新部署应使用空白 PVC、各自独立的数据库与专用沙箱命名空间。PostgreSQL 卷 `data-grasp-postgres-0` 须处于 `Bound` 状态。沙箱 PVC 会在首次创建沙箱时自动申请。Ingress 需支持 WebSocket Upgrade、长连接超时、大体积附件上传，并保留含端口的 `Host` 头。对外仅暴露 Grasp，网关、CDP 与 noVNC 均保持在集群内部。

## 4. 网络策略 {#network}

| 方向 | 需放行端口与协议 |
| --- | --- |
| Ingress → Grasp | TCP `8080`（HTTP 与 WebSocket） |
| Grasp、Runner → PostgreSQL | `grasp-postgres` 的 TCP `5432` |
| Grasp → Gateway | HTTP `sandbox-gateway:8090` |
| kubelet → Gateway Pod | HTTP 8090，启动与存活检查 `/healthz`，就绪检查 `/readyz` |
| Runtime → Grasp | HTTPS 443, WebSocket `/_grasp/runtime` |
| 网关 → Kubernetes API | 集群 API 地址（通常为 `443`） |
| 沙箱 → Grasp | `mcp_advertise` 对应端口（`8080`） |
| 各 Pod → DNS 与上游服务 | 集群 DNS `53`，以及 Git、模型服务与代理服务 |

若集群启用默认拒绝策略，请按上表补齐 NetworkPolicy。Pod 能否访问内网依赖 Pod DNS、CNI 路由、NetworkPolicy、节点防火墙与目标 ACL，宿主机节点可达并不代表 Pod 可达。

## 5. 部署验证 {#verify}

```bash
kubectl -n grasp-sandboxes get deployments,pods,pvc
kubectl -n grasp-system logs deployment/sandbox-gateway --tail=100
```

在 Grasp 中配置模型与 Git 凭据并新建测试会话。待沙箱 PVC 变为 `Bound`、Pod 变为 `Running` 后，逐项验证终端、文件持久化、Agent 与 MCP 往返、IDE WebSocket、应用预览及 noVNC。

| 现象 | 优先排查 |
| --- | --- |
| 创建资源或读取日志报 `forbidden` | 网关 ServiceAccount 与 RoleBinding |
| PVC 长期 `Pending` | StorageClass、CSI 事件、命名空间配额与节点拓扑 |
| Pod 被准入策略拒绝 | `grasp-sandboxes` 命名空间是否放行 `privileged` 容器 |
| `ImagePullBackOff` 或 `exec format error` | 拉取 Secret、镜像地址与节点 CPU 架构 |
| 沙箱引导超时 | 沙箱 Pod 到 Grasp Service 的 DNS 解析与 NetworkPolicy |
| 多人并发登录返回 `429` | `server.trusted_proxies` 与 Ingress 写入的客户端 IP 头 |

## 数据与升级 {#data}

停止项目沙箱时，Grasp 先归档工作区、校验备份，再将工作区挂载设为只读并复核文件状态。Runner 确认释放后会删除沙箱的 Deployment、Secret 和 PVC。唤醒时，Runner 重新创建工作负载，Grasp 从备份恢复工作区。请将备份保存在独立的持久存储中。底层 PV 的保留取决于存储类的回收策略。不要通过删除命名空间来重启服务。

升级前请停止新任务并暂停写入，完整备份两个 PostgreSQL 数据库、S3 安装前缀、需保留的沙箱卷、ConfigMap、Secret 与当前镜像 digest。更新 ConfigMap 或 Secret 后须执行 `kubectl rollout restart`。从备份恢复时，请先保持 `orphanGC.enabled: false`，核对数据库记录与集群实际资源一致后再重新开启，防止误删沙箱。

完整操作说明见仓库中的 [Kubernetes 部署指南](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/k8s/README.md)。
