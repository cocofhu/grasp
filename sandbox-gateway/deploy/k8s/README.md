# Kubernetes 部署

本目录提供 Grasp Server、使用 Kubernetes 驱动的 Gateway 和独立沙箱命名空间的部署示例。每个 Gateway 只运行一种驱动。已有 Docker 或 E2B 资源池的安装可以在 `sandbox.pools` 中添加使用独立 ID 和密钥的新资源池，保留已有沙箱的归属。详见 [Gateway 部署](../../GATEWAY.md)。

请用同一个提交构建 Server、Gateway 和 Runtime 包。清单中的镜像 tag 是占位示例，部署前请替换为对应镜像。默认值与字段说明见[配置总览](../../../CONFIGURATION.md)，独立的 Gateway 配置见 [Kubernetes 示例](../../gateway/config.kubernetes.example.yaml)。

`role-pods-log.yaml` / `rolebinding-pods-log.yaml` 是给已有安装补充读取日志权限的增量补丁，**不是完整部署清单**。新安装使用下列文件，复制到仓库外再按环境修改：

| 文件 | 用途 |
|---|---|
| [rbac.example.yaml](rbac.example.yaml) | 两个命名空间、ServiceAccount、完整且限定作用域的 RBAC |
| [stack.example.yaml](stack.example.yaml) | PostgreSQL 与 Gateway StatefulSet、Redis 7、Server、内部 Service 和 TLS 代理 |
| [ingress.example.yaml](ingress.example.yaml) | 浏览器 HTTPS 入口 |

`grasp-system` 运行 Grasp、Gateway 和单副本 PostgreSQL 16 StatefulSet。Grasp 和 Gateway 使用独立的数据库与账号。沙箱运行在 `grasp-sandboxes`，两个 Gateway Pod 可调度到同一节点，Runner 在集群内登记。Server、PostgreSQL 和 Redis 各一个实例，单节点故障会中断服务。

## 1. 集群与存储前提

- 管理机具有相应管理权限的 `kubectl`、Git、OpenSSL。
- 发布镜像/runtime bundle 使用 Linux amd64。示例为控制面 Pod 指定此架构；gateway 当前创建的沙箱 Pod 不携带 nodeSelector，因此沙箱的可调度节点也须使用匹配架构，混合集群需另行配置调度准入策略。
- 集群 DNS、CNI 和动态存储可用。PostgreSQL 数据卷和每个沙箱 PVC 都需要支持 `ReadWriteOnce` 的 StorageClass。将 StatefulSet 的 `volumeClaimTemplates` 中的 `spec.storageClassName` 及 gateway 的 `kubernetes.storageClass` 占位值替换为集群实际名称。若使用集群默认类，删除 PostgreSQL 卷模板 的 `storageClassName` 字段，并将 gateway 的 `kubernetes.storageClass` 留空。PVC 显式写 `storageClassName: ""` 则表示不使用存储类。
- 沙箱执行 privileged 容器，支持 DinD。`grasp-sandboxes` 必须允许 privileged，节点/准入策略也必须允许；不能用它承诺互不信任租户的强隔离。控制面在另一个 `grasp-system` 命名空间。
- gateway 使用自己的 ServiceAccount 访问 Kubernetes API。Grasp 和沙箱默认 ServiceAccount 不自动挂载 API token，也不授予管理权限。PSA 与 RBAC 机制见 [Kubernetes 命名空间安全标签](https://kubernetes.io/docs/tasks/configure-pod-container/enforce-standards-namespace-labels/)和 [RBAC 文档](https://kubernetes.io/docs/reference/access-authn-authz/rbac/)。

先检查集群实际资源：

```bash
kubectl get nodes -L kubernetes.io/arch
kubectl get storageclass
kubectl get ingressclass
```

不要照搬旧配置示例中某一环境的存储类或 PVC 删除注解。确认 CSI 的回收策略、快照/恢复能力和 DinD 对文件系统的要求。使用私有镜像仓库时，在 `grasp-system` 为两个控制面 Pod 配置 `imagePullSecrets`；在 `grasp-sandboxes` 单独创建拉取 Secret，并填写 gateway 的 `kubernetes.imagePullSecret`。两个命名空间的 Secret 不能相互引用。

## 2. 准备配置、权限和密钥

以下命令从仓库根执行。复制后替换域名、Ingress class、镜像版本/digest、存储类和容量；若改命名空间，还要同步 RBAC subject/resourceNames、Service DNS、Secret 和所有清单中的 namespace。

```bash
grasp_k8s_dir="$HOME/.config/grasp-k8s"
install -d -m 700 "$grasp_k8s_dir"
cp sandbox-gateway/deploy/k8s/*.example.yaml "$grasp_k8s_dir/"
```

`stack.example.yaml` 中需要核对的配置如下。

| 配置 | 本示例值与含义 |
|---|---|
| Grasp `server.public_advertise` | `https://grasp.example.com`，改成浏览器实际访问的入口 |
| Grasp `server.trusted_proxies` | `192.0.2.0/24` 是文档占位值。通过 Ingress 部署时必须替换为 Ingress controller Pod 连接 Grasp 时所在的网段，例如其专用 Pod 子网。Pod 重启后 IP 会变化，不要只填单个 `/32` 地址。未替换时，代理后的用户会共用一个登录额度。只使用直连时填 `[]` |
| Grasp `server.mcp_advertise` | `http://grasp-runner-tools.grasp-system.svc.cluster.local:8094`，供沙箱内独立授权的平台工具访问；自定义 cluster domain 时修改后缀 |
| Grasp `sandbox.pools[0].id` | `cluster` |
| Grasp `sandbox.pools[0].control_url` | `http://sandbox-gateway:8090` |
| `sandbox.pools[0].api_key_env` | `GRASP_GATEWAY_SECRET` |
| `SBGW_RUNNER_URL` | `wss://sandbox-gateway.grasp-system.svc:8444/runner` |

gateway 配置通过 `SBGW_CONFIG` 加载，Grasp 配置通过 `CONFIG_PATH` 加载，不能交换变量名。公共配置放 ConfigMap；Gateway 密钥和加密密钥通过 Secret 注入。两端引用同一个 `gateway-secret`，避免 key 不一致。

镜像只配置在 gateway 的 `kubernetes.image`；资源由 `kubernetes.resources.default/max` 定义，默认 `2 CPU / 4096 MiB / 25 GiB`，上限 `8 CPU / 16384 MiB / 500 GiB`。Grasp 不配置 `image`，内存覆盖 `sandbox_memory_mb: 0`，创建时跟随网关。不要在 Grasp 再复制一份默认镜像或内存，也不要添加 Docker/E2B 后端段。

由集群管理员先创建命名空间和权限：

```bash
kubectl apply -f "$grasp_k8s_dir/rbac.example.yaml"
kubectl auth can-i create deployments.apps -n grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
kubectl auth can-i get pods --subresource=log -n grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
kubectl auth can-i get namespaces/grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
kubectl auth can-i get secrets -n grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
kubectl auth can-i delete pods -n grasp-sandboxes \
  --as=system:serviceaccount:grasp-system:sandbox-gateway
```

每条检查都应返回 `yes`。Gateway 在专用的 `grasp-sandboxes` 命名空间内管理 Deployment、Secret 和 PVC，读取 Pod 状态和日志，并在释放资源时删除残留 Pod。读取单个 Secret 用于确认清理结果。集群级权限仅用于读取和修正该命名空间的标签。请将其他服务的密钥放在不同的命名空间。

首次安装在仓库外生成密钥；以下子 shell 禁止覆盖已有文件。迁移时从备份恢复原加密主密钥，不能重新生成。

```bash
(
  set -eC
  umask 077
  openssl rand -hex 32 > "$grasp_k8s_dir/gateway-secret"
  openssl rand -base64 32 > "$grasp_k8s_dir/secrets-key"
)
```

创建 Secret（文件末尾的换行在导入前去掉，避免 API key 带换行）：

先创建 S3 桶，在仓库外的 `$grasp_k8s_dir/s3.env` 中填写 `GRASP_STORAGE_S3_BUCKET`、`GRASP_STORAGE_S3_ACCESS_KEY_ID` 和 `GRASP_STORAGE_S3_SECRET_ACCESS_KEY`，按需配置端点、区域和路径式寻址。限制文件访问权限，并允许 Grasp Pod 访问对象存储。备份数据库时保留同一安装的完整 S3 前缀及两把 SSH 私钥。首次启动时，PostgreSQL 从 `grasp-postgres-init` 初始化空卷，创建 `grasp` 和 `grasp_gateway`。请保管 `postgres.env`。仅修改 Secret 无法更新库内密码。

从同一提交构建 Server（含 Runtime 包）、Gateway 与沙箱引导镜像，替换全部三个 `replace-with-revision` 标签。两个副本使用同一份 PostgreSQL 清单、Redis 和固定状态密钥。限制 8090 仅供 Server 访问，Redis 与副本端口仅供池内 Gateway 访问。请保留 `gateway.env`，重启时沿用原密钥。

在部署目录的 `server-redis-url` 文件中保存所有 Server 共享的 Redis 连接地址。使用独立的 Server Redis，单副本同样需要此配置。

在受保护的部署目录放入池内 CA 公钥证书 `ca.crt`、证书链 `tls.crt` 和私钥 `tls.key`。证书的 DNS SAN 需包含 `sandbox-gateway.grasp-system.svc`、`sandbox-gateway-0.gateway-peers.grasp-system.svc`、`sandbox-gateway-1.gateway-peers.grasp-system.svc`。自定义命名空间时同步改名。各副本从 Pod 名取得 ID，使用同一份副本地址表。代理终止 TLS 并保留 HTTP/1.1 Upgrade，禁用请求重试。沙箱仅接收公开 CA。

```bash
for key_file in gateway-secret secrets-key server-redis-url; do
  tr -d '\r\n' < "$grasp_k8s_dir/$key_file" > "$grasp_k8s_dir/$key_file.tmp"
  chmod 600 "$grasp_k8s_dir/$key_file.tmp"
  mv "$grasp_k8s_dir/$key_file.tmp" "$grasp_k8s_dir/$key_file"
done
(
  set -eC
  umask 077
  {
    printf 'REDIS_PASSWORD=%s\n' "$(openssl rand -hex 32)"
    printf 'SBGW_STATE_KEY=%s\n' "$(openssl rand -base64 32)"
  } > "$grasp_k8s_dir/gateway.env"
)
kubectl -n grasp-system create configmap gateway-ca --from-file=ca.crt="$grasp_k8s_dir/ca.crt"
kubectl -n grasp-system create secret tls gateway-tls --cert="$grasp_k8s_dir/tls.crt" --key="$grasp_k8s_dir/tls.key"
bash deploy/postgres/credentials.sh "$grasp_k8s_dir/postgres.env"
kubectl -n grasp-system create secret generic gateway-state --from-env-file="$grasp_k8s_dir/gateway.env"
kubectl -n grasp-system create secret generic grasp-postgres --from-env-file="$grasp_k8s_dir/postgres.env"
kubectl -n grasp-system create configmap grasp-postgres-init --from-file=10-grasp.sql=deploy/postgres/init.sql
ssh-keygen -q -t ed25519 -N '' -f "$grasp_k8s_dir/sandbox"
ssh-keygen -q -t ed25519 -N '' -f "$grasp_k8s_dir/gateway"
kubectl -n grasp-system create secret generic grasp-object-store \
  --from-env-file="$grasp_k8s_dir/s3.env"
kubectl -n grasp-system create secret generic grasp-secrets \
  --from-file=gateway-secret="$grasp_k8s_dir/gateway-secret" \
  --from-file=server-redis-url="$grasp_k8s_dir/server-redis-url" \
  --from-file=secrets-key="$grasp_k8s_dir/secrets-key" \
  --from-file=sandbox="$grasp_k8s_dir/sandbox" \
  --from-file=gateway="$grasp_k8s_dir/gateway"
```

该命令用于首次创建，已存在会失败而不覆盖。后续凭据更新按本地 Secret 管理流程执行，保持 `secrets-key` 稳定，并重启相关 Deployment 以加载环境变量。Secret 的 base64 表示不等于加密，应使用集群既有的 Secret 访问控制与备份机制。

## 3. 启动与配置浏览器入口

将 `grasp.example.com` 指向 Ingress，在 `grasp-system` 准备 TLS Secret `grasp-tls`。域名须与 `server.public_advertise` 一致。登记端口及副本端口保持集群内可见。

```bash
kubectl apply --dry-run=server -f "$grasp_k8s_dir/stack.example.yaml"
kubectl apply -f "$grasp_k8s_dir/stack.example.yaml"
kubectl apply -f "$grasp_k8s_dir/ingress.example.yaml"
kubectl -n grasp-system rollout status statefulset/grasp-postgres --timeout=5m
kubectl -n grasp-system rollout status deployment/gateway-redis --timeout=5m
kubectl -n grasp-system rollout status statefulset/sandbox-gateway --timeout=5m
kubectl -n grasp-system rollout status deployment/grasp --timeout=5m
kubectl -n grasp-system get pods,pvc,services
```

全新部署使用空 PVC、各自的数据库与独立沙箱命名空间。Grasp 就绪后运行 `kubectl -n grasp-system exec deployment/grasp -- /app/grasp-server setup-code`，在网页用签发的码创建首位管理员。

PostgreSQL 卷 `data-grasp-postgres-0` 应为 `Bound`。尚无沙箱 PVC 是正常的，首次创建沙箱时才申请。镜像首次下载较慢时先看 Pod Events，不要因等待超时反复删除卷。

检查两个域名的证书和入口规则，再从浏览器网络验证 Grasp。

```bash
kubectl -n grasp-system get ingress grasp
curl --fail --silent https://grasp.example.com/api/health
```

按所用 controller 配置 WebSocket Upgrade、长连接超时、附件大小，并保留含端口的 Host；不要照抄其他 controller 的 annotations。仅开放浏览器入口和本池登记路径。控制、下载、沙箱 CDP/noVNC 和动态端口保持内部访问。预览走 Grasp `/preview/...`，无需额外预览域名。

确认 Ingress 按自身的信任边界设置客户端 IP 头。Grasp 需要取得真实客户端 IP，才能为不同客户端分别计入登录额度。更新 `server.trusted_proxies` 后重启 Grasp。

临时排障可执行 `kubectl -n grasp-system port-forward service/grasp 8080:8080`，访问 `http://localhost:8080/api/health`。端口转发只用于检查；正式登录/预览仍使用配置的公开来源，沙箱下载和工具请求使用集群 Service DNS，Runner 登记使用本池 WSS 域名。

## 4. 网络、内网访问与验收

| 流量方向 | 必须允许的连接 |
|---|---|
| 入口 controller → Grasp | TCP 8080，HTTP 与 WebSocket |
| Grasp、Gateway → PostgreSQL | `grasp-postgres` 的 TCP `5432` |
| Grasp → Gateway | HTTP `sandbox-gateway:8090`，私有控制与服务流 |
| kubelet → Gateway Pod | HTTP 8090 的 `/healthz` 和 `/readyz` |
| 沙箱 Pod → Gateway | HTTP `sandbox-gateway.grasp-system.svc:8091`，凭短授权下载启动包 |
| Gateway → Server | HTTP `grasp:8092`，读取已发布的启动包 |
| Runner → 本池 Gateway | `wss://sandbox-gateway.grasp-system.svc:8444/runner`，代理到本 Pod 的 8093 |
| Gateway → 对端 | `gateway-peers` 下各自的 Pod DNS，HTTPS 8443 |
| Server → Redis | `GRASP_REDIS_URL` 必需，用于共享设备登录会话、通知和临时增量 |
| Gateway → Redis | `SBGW_REDIS_URL` 指定的内部地址和端口，登记 Runner 连接归属并协调资源生命周期 |
| gateway → Kubernetes API | 集群 API 的实际地址/端口（通常 443）和 ServiceAccount 认证 |
| 沙箱 → Grasp | 独立 Service `grasp-runner-tools` 的 8094，仅用于独立授权的 MCP、产物和授权引用等请求 |
| 各 Pod → DNS/依赖 | 集群 DNS 的 UDP/TCP 53；所需 Git、模型、代理和制品服务 |

若集群存在默认拒绝的 NetworkPolicy，按这张表在源和目标命名空间补齐入站/出站规则，并确认 CNI 真正支持所用策略。节点容器运行时还需拉取镜像仓库。示例没有附加一套会覆盖集群现有边界的通用放行策略。

沙箱 Pod 须能解析并访问池内 Service。滚动重启使用 `kubectl -n grasp-system rollout restart statefulset/sandbox-gateway`。单副本退出时已有流可能断开，Runner 重连后应重新发起只读检查。不要重放结果未知的写请求。若调整副本数，须同步证书 SAN 与 `SBGW_REPLICA_ORIGINS`，每个地址只指向指定副本。详见[副本配置](../../GATEWAY.md#replicated-control-plane)。

登录 Grasp 后配置工作区模型和 Git 凭据，通过 UI 创建测试会话。当前镜像只有环境和 bootstrap，由 Gateway 注入 `GRASP_RUNTIME_URL` 与短期下载凭据；不能仅凭手工 `AGENT_PROVIDER` create 请求验收。检查沙箱 PVC `Bound`、Pod `Running`，然后实测终端、文件、Agent/MCP 往返、IDE WebSocket、注册应用预览与 noVNC。

```bash
kubectl -n grasp-sandboxes get deployments,pods,pvc
kubectl -n grasp-system logs -l app=sandbox-gateway -c gateway --prefix --tail=100
```

再进入新建沙箱的 Grasp 终端执行，替换示例目标：

```bash
getent hosts git.internal.example.com
curl --connect-timeout 5 --max-time 15 -I https://git.internal.example.com
```

| 现象 | 优先检查 |
|---|---|
| `forbidden` 创建资源/读取日志 | 报错资源、命名空间、gateway SA 与 RoleBinding subject；日志补丁不代替完整 RBAC |
| PVC `Pending` | StorageClass/default class、CSI Events、容量/配额、节点拓扑、RWO 挂载冲突 |
| Pod 被准入拒绝 | 沙箱命名空间 PSA 标签、额外准入策略是否允许 privileged |
| `ImagePullBackOff` / `exec format error` | 仓库连通性、同命名空间拉取 Secret、镜像与节点架构 |
| bootstrap 超时/退出 | 检查沙箱 Pod 到 Gateway 8091、Gateway 到 Server 8092 的 DNS、策略及短授权，避免记录密钥 |
| Gateway 探针持续失败 | 在 Pod 的 8090 端口检查启动与存活探针 `/healthz`。若只有就绪探针 `/readyz` 返回 503，检查排空状态、Redis、状态密钥和池身份 |
| 停止一直等待 | 工作区是否仍有写入、备份容量、Pod 和 PVC 的删除事件 |
| UI 通但终端/预览失败 | Ingress WebSocket/Host/超时、Runner 登记状态和应用端口注册 |
| 多个用户同时登录返回 429 | 核对 `server.trusted_proxies` 和 Ingress 设置的客户端 IP 头 |

## 5. 数据生命周期、升级和恢复

| 数据 | 本示例持久化位置 |
|---|---|
| Grasp 业务数据与文件 | PostgreSQL 库 `grasp` 和 S3 安装前缀 |
| Gateway 清单与连接元数据 | PostgreSQL 库 `grasp_gateway` |
| 两个数据库 | `grasp-system/data-grasp-postgres-0` PVC，凭据保存在 `grasp-postgres` Secret |
| 加密主密钥、Gateway 密钥 | `grasp-system/grasp-secrets`；独立保存受保护的恢复副本 |
| 每个沙箱的 workspace、工具缓存、DinD/BuildKit 和 `/tmp` | `grasp-sandboxes` 中 gateway 创建的沙箱 PVC；不包含整个容器文件系统 |

停止项目沙箱时，Grasp 先归档工作区、校验备份，再将工作区挂载设为只读并复核文件状态。Gateway 确认释放后会删除沙箱的 Deployment、Secret 和 PVC。唤醒时，Gateway 重新创建工作负载，Grasp 从备份恢复工作区。请将备份保存在独立的持久存储中。底层 PV 的保留取决于存储类的回收策略。不要通过删除命名空间来重启服务。

升级前等待活动任务结束，停止新任务，在维护窗口暂停写入，对 Grasp/gateway 数据和需要保留的沙箱卷做一致备份，并保存 ConfigMap、原 Secret、镜像 digest 和命名空间绑定。先在独立环境演练恢复，确认附件引用及加密凭据可读。不要只备份数据库却丢掉 blobs 或 `GRASP_SECRETS_KEY`。

更新镜像或配置后 apply 本地清单。Secret/ConfigMap 变化不能保证进程重载，需对受影响的 StatefulSet 或 Deployment 执行 `kubectl rollout restart` 并等待就绪；Server 为单副本，重启期间会有维护中断。Server、Gateway 和 Runtime 须使用匹配版本。更换依赖新 runtime 的沙箱环境镜像前先升级 Grasp 服务端。已有沙箱的环境镜像不会因修改默认值自动更新，见[镜像与 runtime 契约](../../sandbox/README.md)。

恢复时使用兼容版本和同一备份集，还原原加密密钥与 gateway 清单，再核对实际沙箱资源。保持 `orphanGC.enabled: false`，直到确认 DB 与资源一致，避免把未恢复元数据的沙箱误作孤儿删除。数据库升级后的回滚应恢复兼容备份，不能仅回滚 Deployment 镜像。完成真实会话验收后再恢复业务。

## 6. 一次性单机双副本验收

在全新 Linux amd64 测试机的干净提交上执行。需要本地 Docker（可运行 privileged K3s，主机能访问新网桥上的容器 IP）、Go、Python 3.10+、OpenSSL、ssh-keygen、curl 和 kubectl。网桥需支持 Pod 转发，Pod 和 Service 分别使用 10.134.0.0/16、10.135.0.0/16，先确认没有网段冲突。脚本通过本机 Docker socket 新建节点，只读该节点生成的 kubeconfig，不接受已有集群地址。无需云凭据、模型或厂商 API。

```bash
work=$(mktemp -d)
python3 -m venv "$work/env"
"$work/env/bin/pip" install PyYAML 'moto[server]==5.2.7'
"$work/env/bin/python" -B scripts/test-k8s-probe.py
"$work/env/bin/python" -B scripts/k8s-smoke.py \
  --namespace grasp-v3-test --sandbox-image universal-sandbox:v3-test
```

两个参数可省略，默认使用随机名。示例使用 `grasp-v3-test` 和 `grasp-v3-test-system`。指定的镜像标签必须尚未使用，脚本从当前提交构建临时镜像并导入节点。已有对应版本的 K3s 离线包时追加 `--airgap-images /path/to/k3s-airgap-images-amd64.tar.zst`（v1.33.5+k3s1）。K3s 数据和镜像层使用 Docker 匿名磁盘卷。API 就绪后先等节点注册，再等全部节点 Ready。节点内用 local-path 动态卷、独立的 PostgreSQL 16 与 Redis 7，先确认两者就绪再启动依赖服务。宿主启用临时 Moto S3。Server、Gateway、Runtime 和引导镜像从同一工作树构建。脚本核对 Server 提交、池驱动、权限、探针、工作负载与分配，任何一步失败均返回非零。

- 使用示例的 StatefulSet、角色、存储和 TLS 代理。验收专用 NodePort 仅在临时 Docker 网桥使用，没有主机端口映射。通过 Service 选择器固定 Runner 登记位置。测试端作为 Server 的 Manager，用单独的 PG schema 和测试 S3 发布启动包，Gateway 的包来源指向该测试读取器。通过带 TLS 的故障代理向新节点转发 Gateway 的 ServiceAccount 请求。
- 两副本都要在命名空间身份不可读时返回 `/readyz` 503，`/healthz` 保持可用。入口 B 第一次创建 Deployment 收到 504，确认一条 creating、一个 PVC、一个 Secret 和零工作负载。确认 B 已记录待核对结果后等待三秒，趁 B 的 Pod 身份有效时仅转交一次原请求，必须收到真实 201 并丢弃响应。随后移除 B，由 A 核对原分配已运行、工作负载唯一且沿用原 PVC 与 Secret。恢复 B 后核对同一批对象和 A 的 Runner 租约，经 B 写入随机文件。向 A 发 SIGTERM，核对退出码、B 的新租约、同一个 Pod/PVC 及 SSH 实际读回。
- 检查活动、归档、封存并释放，核对 Deployment、ReplicaSet、Pod、PVC、Secret 和关联 PV 清零。B 退出后从 A 恢复原分配。新实例的文件、目录权限与属主一致，交还临时写权后再次写入。滚动重启两个副本后再从 B 核对租约和服务。总计只允许两次 Deployment POST。最后确认分配和沙箱对象清零，保留对照对象直至销毁测试节点。
- 成功或异常退出都会移除本次节点、匿名卷、网桥及临时业务镜像。基础镜像可复用。该入口使用正式 bootstrap、Runner 和 SSH，采用轻量环境镜像。临时镜像为 `startup-check` 补上正式 `toolchains` 阶段的 SSH 与 PAM 设置，构建时用 `sshd -T` 检查密码登录，使用每次启动独立生成的密码做实际读写。Ingress 只做服务端校验，未覆盖公网入口、浏览器会话、完整 Agent 工具链、跨主机和生产 CSI。外部独立环境仍需按上文核验。
