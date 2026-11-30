---
title: 用 Kubernetes 部署
navTitle: Kubernetes 部署
description: 在集群中部署 Grasp 和 Kubernetes 驱动网关，沙箱运行在独立命名空间，包含 RBAC、密钥、入口、网络和验收。
section: deploy
order: 17
keywords: [Kubernetes, K8s, kubectl, RBAC, ServiceAccount, PVC, StorageClass, Ingress, NetworkPolicy, 命名空间, 部署]
---

![动画：改好 stack.example.yaml，先 apply RBAC 并用 kubectl auth can-i 核对，再部署控制面并等待 rollout；控制面在 grasp-system，网关用 ServiceAccount 在 grasp-sandboxes 创建沙箱 Pod 和 PVC；最后逐项验收。](/assets/help/video/deploy-k8s-zh.mp4)

示例部署由三部分组成：控制面命名空间 `grasp-system` 中的 Grasp 和网关，沙箱命名空间 `grasp-sandboxes`，以及可选的 Ingress。这是单副本 SQLite 基线，用 `Recreate` 更新，不提供高可用；不能只调高 replicas 或把 SQLite 放到 NFS 上当作多副本。

| 文件 | 用途 |
| --- | --- |
| `rbac.example.yaml` | 两个命名空间、ServiceAccount 和限定作用域的 RBAC |
| `stack.example.yaml` | 两个服务的 ConfigMap、PVC、Deployment 和 ClusterIP Service |
| `ingress.example.yaml` | 可选的 HTTPS 入口，需要已有 Ingress controller 和证书 |

## 部署前确认 {#before}

```bash
kubectl get nodes -L kubernetes.io/arch
kubectl get storageclass
kubectl get ingressclass
```

- 发布镜像是 Linux amd64。沙箱 Pod 不带 nodeSelector，能调度沙箱的节点也必须是 amd64。
- 需要支持 `ReadWriteOnce` 的 StorageClass，控制面两个 PVC 和每个沙箱 PVC 都要用。
- 沙箱是 privileged 容器，`grasp-sandboxes` 的 Pod Security 标签和准入策略必须允许。它不能用来隔离互不信任的租户。
- 私有镜像仓库时，两个命名空间各自创建拉取 Secret，不能跨命名空间引用；沙箱那份填到网关的 `kubernetes.imagePullSecret`。

## 1. 改好清单 {#manifests}

```bash
grasp_k8s_dir="$HOME/.config/grasp-k8s"
install -d -m 700 "$grasp_k8s_dir"
cp sandbox-gateway/deploy/k8s/*.example.yaml "$grasp_k8s_dir/"
```

替换域名、Ingress class、镜像 digest、存储类和容量。`stack.example.yaml` 里最关键的几项：

| 配置 | 示例值与含义 |
| --- | --- |
| `server.public_advertise` | `https://grasp.example.com`，浏览器实际访问的入口 |
| `server.mcp_advertise` | `http://grasp.grasp-system.svc.cluster.local:8080`，沙箱 Pod 回连 Grasp |
| `server.trusted_proxies` | `192.0.2.0/24` 是占位值，换成 Ingress controller Pod 连接 Grasp 时所在的网段。Pod IP 会变，不要只填单个 `/32`；只用直连时填 `[]` |
| `sandbox.gateway_url` | `http://sandbox-gateway.grasp-system.svc.cluster.local:8080` |
| `sandbox.gateway_transport` | `gateway`，由网关转发沙箱连接，不要求直连 Pod IP |
| `kubernetes.enableLoadBalancer` | `false`，沙箱只需要 ClusterIP，不为每个沙箱申请外部 IP |

镜像和资源只在网关配置：`kubernetes.image`，以及 `kubernetes.resources.default/max`（默认 2 CPU / 4096 MiB / 25 GiB，上限 8 CPU / 16384 MiB / 500 GiB）。Grasp 不配镜像，`sandbox_memory_mb: 0` 跟随网关。

## 2. 先建权限，再建密钥 {#rbac}

```bash
kubectl apply -f "$grasp_k8s_dir/rbac.example.yaml"
kubectl auth can-i create deployments.apps -n grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
kubectl auth can-i get pods --subresource=log -n grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
```

两条都应返回 `yes`。网关只拿到沙箱命名空间内 Deployment、Service、Secret、PVC 的管理权和 Pod 的读取权，不要给它 `cluster-admin`。

首次安装生成密钥（迁移时从备份恢复原加密主密钥，不要重新生成）：

```bash
(
  set -eC
  umask 077
  openssl rand -hex 32 > "$grasp_k8s_dir/gateway-api-key"
  openssl rand -base64 32 > "$grasp_k8s_dir/secrets-key"
)
```

去掉 key 文件末尾的换行后创建 Secret：

```bash
kubectl -n grasp-system create secret generic grasp-secrets \
  --from-file=gateway-api-key="$grasp_k8s_dir/gateway-api-key" \
  --from-file=secrets-key="$grasp_k8s_dir/secrets-key"
```

## 3. 部署与入口 {#deploy}

```bash
kubectl apply --dry-run=server -f "$grasp_k8s_dir/stack.example.yaml"
kubectl apply -f "$grasp_k8s_dir/stack.example.yaml"
kubectl -n grasp-system rollout status deployment/sandbox-gateway --timeout=5m
kubectl -n grasp-system rollout status deployment/grasp --timeout=5m
kubectl apply -f "$grasp_k8s_dir/ingress.example.yaml"
curl --fail --silent https://grasp.example.com/api/health
```

Grasp 就绪后签发安装码，在网页用它创建首位管理员（30 分钟内有效）：

```bash
kubectl -n grasp-system exec deployment/grasp -- /app/grasp-server setup-code
```

全新部署使用空 PVC、各自的数据库和独立的沙箱命名空间。控制面两个 PVC 应为 `Bound`；沙箱 PVC 在首次创建沙箱时才申请。Ingress 要支持 WebSocket Upgrade、长连接超时和附件大小，并保留含端口的 Host。只暴露 Grasp，网关、CDP、noVNC 保持在集群内部。

## 4. 网络 {#network}

| 方向 | 需要放行 |
| --- | --- |
| Ingress → Grasp | TCP 8080，HTTP 和 WebSocket |
| Grasp → 网关 | TCP 8080，控制 API 和 v2 WebSocket |
| 网关 → Kubernetes API | 集群 API 地址，通常 443 |
| 网关 → 沙箱 | SSH 22、会话 8765、IDE 8744、CDP 9222、noVNC 6080 和登记的应用端口 |
| 沙箱 → Grasp | `mcp_advertise` 的 8080 |
| 各 Pod → DNS 与依赖 | 集群 DNS 的 53，以及 Git、模型和代理服务 |

集群默认拒绝时按这张表补齐 NetworkPolicy。Pod 能否访问内网取决于 Pod DNS、CNI 路由、NetworkPolicy、节点防火墙和目标 ACL；节点能访问不代表 Pod 能访问。

## 5. 验收 {#verify}

```bash
kubectl -n grasp-sandboxes get deployments,pods,pvc,services
kubectl -n grasp-system logs deployment/sandbox-gateway --tail=100
```

在 Grasp 里配置模型和 Git 凭据，创建测试会话。沙箱 PVC `Bound`、Pod `Running` 后，实测终端、文件、Agent 与 MCP 往返、IDE WebSocket、应用预览和 noVNC。

| 现象 | 先查 |
| --- | --- |
| 创建资源或读日志 `forbidden` | 网关 ServiceAccount 和 RoleBinding |
| PVC `Pending` | StorageClass、CSI Events、配额和节点拓扑 |
| Pod 被准入拒绝 | 沙箱命名空间是否允许 privileged |
| `ImagePullBackOff`、`exec format error` | 拉取 Secret、镜像和节点架构 |
| 引导超时 | 沙箱到 Grasp Service 的 DNS 和网络策略 |
| 多人同时登录返回 429 | `server.trusted_proxies` 和 Ingress 设置的客户端 IP 头 |

## 数据与升级 {#data}

网关的 **Stop** 把沙箱缩容到 0 并保留 PVC；**Destroy** 删除该沙箱的 Deployment、Service、Secret 和 PVC。Grasp 的停止和空闲回收可能调用 Destroy。删除命名空间会连 PVC 一起删除，不能用来重启。

升级前停新任务、暂停写入，备份两个控制面 PVC、需要保留的沙箱卷、ConfigMap、Secret 和镜像 digest。ConfigMap 或 Secret 改动后要 `kubectl rollout restart`。恢复时保持 `orphanGC.enabled: false`，确认数据库和集群资源一致后再打开，避免误删沙箱。

完整说明见仓库中的 [Kubernetes 部署指南](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/k8s/README.md)。
