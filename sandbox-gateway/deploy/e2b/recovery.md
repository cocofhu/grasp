# 全新 E2B 池的双 Gateway 故障演练

在专用 Linux amd64 临时机的仓库根目录执行。每次命令新建一套 Grasp Server、两个独立 Gateway 进程、PostgreSQL 16、Redis 7、回环 S3 测试桶和 SSH 密钥。Gateway 共用安装标识、池、数据库、状态密钥和 Redis。脚本选择 `local-demo`，以安装码创建第一个管理员，创建一个项目和会话，不提交模型请求。只在隔离机运行，禁止外部访问 Server 的临时端口。普通部署的双副本 Compose、私有源和密钥配置见 [部署说明](README.md#两份配置文件)。

## 构建与依赖

需要 Go 1.26.12、Node 24、Python 3.10+、Git、OpenSSL、OpenSSH 客户端和本机 Docker。使用能访问本机 Docker socket 的用户，确保容器内的 postgres 用户可读仓库的 `deploy/postgres/init.sql`。不要使用远程 Docker 上下文。

```bash
set -euo pipefail
umask 077
out=$(mktemp -d)
rev=$(git rev-parse HEAD)
go build -ldflags "-X github.com/cocofhu/grasp/plugins/http/internal/version.commit=${rev:0:7}" -o "$out/grasp" ./cmd/grasp
(cd sandbox-gateway/gateway && go build -o "$out/gateway" ./cmd/server)
./scripts/build-sandbox-runtime.sh "$out/runtime"
python3 -m venv "$out/test"
"$out/test/bin/python" -m pip install 'moto[server]==5.2.7' 'websocket-client==1.9.2'
for image in postgres:16 redis:7-alpine haproxy:3.0-alpine; do docker pull "$image"; done
drill=("$out/test/bin/python" -B scripts/e2b-recovery-smoke.py
  --server "$out/grasp" --gateway "$out/gateway" --runtime "$out/runtime/sandbox-runtime.tgz")
```

## 本地模拟

```bash
fixture="grasp-e2b-fixture:${rev:0:12}"
docker build -t "$fixture" -f sandbox-gateway/deploy/e2b/fixture.Dockerfile sandbox-gateway/sandbox
for step in auto wake connect; do
  "${drill[@]}" --case "$step" --mock-image "$fixture"
done
docker image rm "$fixture"
```

此模式不需要提供方凭据。控制 API 和私有 envd 由 Python 模拟，暂停使用 Docker freeze，Connect 解冻并轮换两种访问令牌。临时镜像仅供演练，运行仓库的 bootstrap、Server 下发的 runtime、真实 Runner 和 SSH。它不能证明 Firecracker 的持久性、正式镜像依赖或内存快照可用性。

## 仅由操作者在全新 Embed 临时机执行

这一步会构建模板、创建和删除真实 guest。不要指向现有池。先在独立的 Embed 环境准备好以下变量。使用本次安装专属的密钥，关闭 shell 跟踪。对模板构建和实测使用同一组地址。

| 变量 | 取值 |
| --- | --- |
| `E2B_API_KEY` | 从临时池的私有凭据源导出，勿写入命令行和日志 |
| `E2B_API_URL` | Embed 控制 API 源，例如 `http://127.0.0.1:3000`，按实际映射填写 |
| `E2B_SANDBOX_URL` | 不同的私有 traffic proxy 源，按实际映射填写，保留沙箱 ID、端口、流量和 envd 访问头。两个 URL 均不带路径或末尾斜杠 |
| `SANDBOX_OCI_IMAGE` | 当前 checkout 匹配的完整 Grasp 环境镜像，使用 `仓库/镜像@sha256:完整摘要` |
| `GATEWAY_IP` | 临时机上 guest 可达的专用私网 IPv4，须能在该地址绑定监听 |

仅允许 guest 访问该地址的 TCP 18091 和 18443。前者是隔离机内的 HTTP bootstrap，后者是带临时信任根的 WSS Runner。支持内网例外时，在新建 Embed 的 orchestrator 环境中将 `ALLOW_SANDBOX_INTERNAL_CIDRS` 设为该 IP 的 `/32`，同时限制主机防火墙和路由。不要向 guest 开放 Server、8092 包源、私有转发、数据库或 provider API。独立部署跨机时按部署说明使用 HTTPS 下载。

```bash
: "${E2B_API_KEY:?}" "${E2B_API_URL:?}" "${E2B_SANDBOX_URL:?}" "${GATEWAY_IP:?}" "${SANDBOX_OCI_IMAGE:?}"
export E2B_API_KEY E2B_API_URL E2B_SANDBOX_URL
python3 -m venv "$out/builder"
"$out/builder/bin/python" -m pip install -r sandbox-gateway/deploy/e2b/requirements-build.txt
"$out/builder/bin/python" sandbox-gateway/deploy/e2b/prepare-template.py \
  --image "$SANDBOX_OCI_IMAGE" --alias "grasp-v4-$(openssl rand -hex 6)" --name standard \
  --cpu-count 2 --memory-mb 3072 --minimum-workspace-gib 20 --min-free-disk-mb 21504 \
  --output "$out/template.json"
for step in auto wake connect; do
  "${drill[@]}" --case "$step" --embed-template "$out/template.json" --gateway-ip "$GATEWAY_IP"
done
```

实测以探针的 `workspaceAvailableBytes` 及每次启动时的 `df` 为准。Embed 可能忽略扩容请求。20 GiB 预留不足时停止，修正模板或提供方配置后重建。不要降低容量检查。探针必须确认镜像级别、bootstrap 摘要、正式依赖与 CPU、内存，并已删除临时探针实例。保留系统 SSH 的真实启动条件，Runner 启动时会在停止系统 SSH 之后重建 `/run/sshd`。

## 通过条件与回收

HAProxy 将 Runner 与下载固定在 A，Server 控制请求先到 B。B 经私有 TLS 向 A 开流。回环控制代理在提供方返回成功、B 尚未收到响应时终止本次启动的 B，随后控制请求到 A。脚本通过 Server 的终端 WebSocket 在工作区写入随机标记，恢复后通过 SSH 再次校验 SHA-256、目录模式和属主 `700:0:0`。

| 用例 | 中断与恢复 | 提供方操作次数 |
| --- | --- | --- |
| `auto` | 丢失 pause 204。确认 Gateway 为 stopping，Server 正在释放。只读 PostgreSQL 等待 Server 自动确认停止，再唤醒 | 创建 1，暂停 1，Connect 1 |
| `wake` | 同样丢失 204，在释放未完成时调用 Server 的 wake，原写方先补完同一释放 | 创建 1，暂停 1，Connect 1 |
| `connect` | 正常暂停，丢失 Connect 成功响应。提供方已运行，Gateway 仍为 creating。再经 Server 唤醒以刷新私有凭据 | 创建 1，暂停 1，Connect 2 |

每轮记录源码版本、包摘要、项目请求号、池、安装归属、分配号、提供方 ID、绑定摘要和实际调用数。原生暂停 `keep=1` 的快照归属于原 guest，恢复时 ID 和绑定均不变。该流程不产生独立模板快照。多历史快照的迟到结果、归属和新代次由 Gateway 的 `TestLateSnapshotAndRestoreAcrossReplicas` 等替身用例验证，须单独报告实测范围。

每轮结束只通过 A 删除本次分配，并按安装标识确认 `running=0 paused=0 journals=0`。失败后先核对输出中的安装标识、分配号和实例，再决定是否重试。强制结束脚本或清理失败时，在该临时池复核对应资源，不按名称批量删除。模板和 Embed 基础设施由操作者回收。保留脱敏证据后删除本次 `$out` 临时目录。
