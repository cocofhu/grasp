# V5 双池与双入口复验

仅在专用、隔离的 Linux amd64 测试机运行。使用完整插件配置，禁止外部访问 Server 临时端口。需要本机 Docker、Go 1.26.12、Node 24、Python 3.10+、Git、OpenSSL 和 ssh-keygen。确保容器内 postgres 用户能读 `deploy/postgres/init.sql`。两轮脚本各自新建数据库、Redis、MinIO、工作目录与 Gateway，不接收线上 DSN、桶或 kubeconfig。请禁用 shell 跟踪，只用本地 Docker socket。

## 构建

在干净 checkout 的根目录执行。保留版本、各构建摘要和脱敏的检查结果，勿上传模板报告、原始日志或含凭据的文件。

```bash
set -euo pipefail
umask 077
out=$(mktemp -d)
rev=$(git rev-parse HEAD)
go build -ldflags "-X github.com/cocofhu/grasp/plugins/http/internal/version.commit=${rev:0:7}" -o "$out/grasp" ./cmd/grasp
(cd sandbox-gateway/gateway && CGO_ENABLED=0 go build -o "$out/gateway" ./cmd/server)
./scripts/build-sandbox-runtime.sh "$out"
go test -c -o "$out/probe" ./cmd/grasp
python3 -m venv "$out/env"
py="$out/env/bin/python"
"$py" -m pip install boto3 redis requests websocket-client PyYAML
"$py" -B scripts/test-v5.py -v
v5=("$py" -B scripts/v5-smoke.py --server "$out/grasp" --gateway "$out/gateway"
    --runtime "$out/sandbox-runtime.tgz" --probe "$out/probe")
```

## 补充 Go 回归

以下命令用独立的 PostgreSQL 和 Redis 容器运行真实队列派发回归。两边使用不同的临时 schema、相同账号和项目名，两个轮次同时活跃。由受控 guest 验证本侧获准、跨入口拒绝和结束后失效。对象存储为 Go 测试替身。分库分角色与实际 MinIO 由下方 `entries` 验证。

```bash
PYTHONPATH=scripts "$py" -B - <<'PYTEST'
import os, subprocess
from urllib.parse import urlsplit
from backend_probe import TestPostgres
pg = TestPostgres()
env = dict(os.environ, TEST_POSTGRES_DSN=pg.server["dsn"],
           TEST_REDIS_ADDR=urlsplit(pg.gateway["SBGW_REDIS_URL"]).netloc)
subprocess.run(["go", "test", "-count=1", "-v", "-run", "^TestPlatformTurnEntries$", "./cmd/grasp"],
               env=env, check=True)
PYTEST
```

## 操作者在两台临时机复验

在控制机上准备 [V3 的 K3s 依赖](../../sandbox-gateway/deploy/k8s/README.md) 和 kubectl。脚本用本机 Docker 启动特权 K3s 临时节点，独立命名空间内运行两个 Gateway。使用 [V4 的标准模板报告和地址](../../sandbox-gateway/deploy/e2b/recovery.md)，在另一台专机保留 Embed。将 `E2B_API_URL`、`E2B_SANDBOX_URL` 和 `E2B_API_KEY` 仅导出到运行命令的环境。控制和私有代理可分别转发到控制机回环地址。两池使用同一份 `--gateway` 文件。控制机上的两个 E2B Gateway 需要为 guest 提供可达的私网 IPv4，限制访问到 bootstrap 18091 与 Runner WSS 18443。

- 直连时 `GATEWAY_IP` 为控制机上能绑定且 guest 可达的私网地址。
- 通过双机转发时 `GATEWAY_IP` 为 Embed 专机上 guest 可达的私网地址。给下面的 `real` 参数追加 `--embed-forwarded`。脚本只监听控制机的 `127.0.0.1:18091` 和 `127.0.0.1:18443`，给 guest 的地址与证书仍用 `GATEWAY_IP`。在两机之间预先建立从该私网地址两端口到控制机同端口的 TCP 转发，保持到清理结束。按 V4 核对 guest 的路由和访问范围，不要把业务 Server、数据库或控制 API 暴露给 guest。脚本不会修改 SSH 或防火墙设置。

```bash
real=(--k3s --embed-template "$REPORT" --gateway-ip "$GATEWAY_IP")
# 经双机转发时追加 real+=(--embed-forwarded)
# 有 V3 匹配的离线包时追加 real+=(--airgap-images "$K3S_ARCHIVE")
for phase in routing entries; do
  "${v5[@]}" --case "$phase" "${real[@]}"
done
```

## 无外部服务的模拟

```bash
image="grasp-v5:$(openssl rand -hex 8)"
docker build -t "$image" -f sandbox-gateway/deploy/e2b/fixture.Dockerfile sandbox-gateway/sandbox
for phase in routing entries; do
  "${v5[@]}" --case "$phase" --cluster-mock-image "$image" --mock-image "$image"
done
docker image rm "$image"
```

两池各自运行 V4 的 Docker 提供方替身，使用真实 Gateway、Runner 和 SSH。可独立替换任一侧参数。只有 `--k3s` 和 `--embed-template` 组合可用于双机实测。

## 判据与限制

- `routing` 保留 Server 配置、密钥、数据库和登录态，仅重启切换新项目默认池。确认第二池先为空，再用同一进程读两个项目同路径的不同标记。
- `entries` 在同一 PostgreSQL 实例分库分角色，业务侧共用 Redis DB 0 和同一 MinIO 桶。每侧建立同名账号和项目，核对相同本地编号与不同分配，逐方向验证登录、会话、历史、产物版本和工具授权。每次都要先读到本侧样本。用对方项目 ID 创建会话应被拒绝。检查安装标记、bootstrap、payloads、会话频道和同坐标的增量缓存。
- Go 探针模拟 Worker 写入 FIFO 检查点，经实际池绑定签发授权，通过两台 Server 的 Runner 监听器验证工具与目标发现。用编译后的 MCP Host 与受控目标执行器分别验证按助手名新建和向本侧已有会话投递。通过 Runner 入口重放并核对回执、执行次数和两份目标历史。已有会话只传 `targetSessionId`、任务和请求号，先确认本侧成功，再换新请求号提交对方的目标 ID，必须拒绝。两种请求改用对方的来源会话或跨入口令牌也必须失败。#1883 复验最终契约与真实 Agent。
- 每次切换后分别重做双侧读回，检查绑定、SHA-256 和工作区 `700:0:0`。K3s 核对新租约与原对象 UID。Embed 保持 A 上的 Runner，停止控制副本 B。每轮只删除本次确认的分配，核对工作负载、卷、实例和恢复记录，再释放本轮临时资源。失败或中断时先按本轮归属核对，禁止按名称批量清理。标准模板和两台专机由操作者管理。
- 不调用外部模型，不验收 UI、AGS、升级或生产切换。临时构建目录在留存摘要后由本次操作者回收。

### K3s 首次握手

按 [双机复审记录](https://github.com/cocofhu/grasp/pull/1964#issuecomment-8138931003) 复验时，从同一提交重新构建 Gateway。每个副本的 Kubernetes 驱动对 Core、Apps 和 metadata 共用 25 QPS、突发 50 的预算。记录首个项目进入 running 的结果、首条流耗时及 Runner 登录到 WS 到达的间隔。保持原有 3 秒握手窗口和对象身份复查。

本地可执行 `(cd sandbox-gateway/gateway && go test ./internal/driver/kubernetes -run '^TestRunnerClientBudget$' -count=1)`。测试用虚拟时钟隔离 client-go 等待时间。实际网络、API 服务端负载和多副本总请求量仍需在实机观察。

### 记录结果

每轮保留输出中的提交号、构建 SHA-256、提供方类型和切换前后的绑定摘要。`entries` 应有三次双向隔离检查通过，最后两池均应清空并输出 `ok   scoped cleanup complete`，进程正常退出。只记录脱敏摘要。任一命令超时、探针跳过、仅有拒绝而无成功对照、清理未完成或使用模拟提供方，都不能记为双机通过。
