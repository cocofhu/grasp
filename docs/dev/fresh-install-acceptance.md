# V6 全新安装验收记录

2026-12-28 · [#1883](https://github.com/cocofhu/grasp/issues/1883) · `release/grasp-refactor-phase-1`

**结论**　六个安装作业和两种移除 Artifact 的 Web 组合都从空库启动。Agent 切换、两次重启重连、预览和维护者记录的故障序列通过。范围限于全新安装。腾讯云 AGS 暂缓，未验证旧库升级、付费模型推理、生产网络或生产切换。

## 如何定位这一次构建

| 证据 | 版本与核对方式 |
| --- | --- |
| 本次工作树 | 从 GitHub 重新获取 [release 合入点](https://github.com/cocofhu/grasp/commit/5ac65751e925951263c267e4b4bdc26232a51abe)。本次执行清单、依赖、快照、协议、定向测试与文档检查。 |
| [#1967 检查](https://github.com/cocofhu/grasp/pull/1967/checks) | 本次核对原始作业日志。分支重启检出 `6896ae81b`，PR 安装、Agent、重启和 Server 等作业检出试合 `45acb2a3a`。合入时 39 项检查均成功，合入后另有一条 [PR policy](https://github.com/cocofhu/grasp/actions/runs/52260674573/job/161613467148)。路径过滤情况见下文。 |
| [维护者的本轮 MiniInfra 记录](https://github.com/cocofhu/grasp/issues/1883#issuecomment-8144863391) | 含 A8 的 `6896ae81b`。复用该轮实测，未申请或操作机器。两台临时机已销毁，逐台查询 404，清单匹配 0。此前的试合和缺 A8 的轮次不计入本表。 |

三次提交的 Git 树均为 `f43d351739b544e7a9c15cd40a8ee3fb699b477f`。在仓库根目录用 Bash 核对，再从合入点的干净工作树复现。提交号会写入构建，树相同不保证重建后的二进制摘要相同。

```bash
base=5ac65751e925951263c267e4b4bdc26232a51abe
head=6896ae81b6571ac2011f2f35b1392c4efb6c95b0
merge=45acb2a3a23e659bdcaeba76d85bc2dcca84830a
git fetch --no-tags origin "$base" "$head" "$merge"
git show -s --format='%H %T' "$base" "$head" "$merge"
git diff --exit-code "$head" "$base"
# 示例为六个安装作业中的 full。核对 checkout、build 行与逐项结果。
gh api repos/cocofhu/grasp/actions/jobs/161598373652/logs |
  grep -E 'HEAD is now at|Z build [0-9a-f]{40} |Z ok   '
```

## 空库启动与裁剪

[安装作业](https://github.com/cocofhu/grasp/actions/runs/52256051580) 使用 Ubuntu 24.04 amd64、Go 1.26.12、Docker、PostgreSQL 16、Redis 7 和 Moto 5.2.7 提供的临时 S3 桶。Web 组合另用 Node 24.22.3 和 Chromium。八次日志里的 Gateway SHA-256 前缀均为 `fe6aba1f6455`，Runtime 清单版本前缀为 `013d46f1807a`，镜像等级为 5。[构建脚本](../../scripts/build-profile.py)以 `startup-check` 为基础构建 `bootstrap` 阶段，表中记录该引导镜像的 ID。完整 CLI 镜像另见 Agent 作业。

本次在临时源码副本中重新生成了左侧四列计数。路由按 OpenAPI 的有效方法和路径计，MCP 按提供方与注册工具计，表数包含 `grasp_bootstrap`。右侧两列来自对应作业的 `build` 行与实测。“—”表示本轮没有该选择的空库启动证据。

| 选择 | 插件 | 路由 | MCP 提供方 / 工具 | 表 | Server / 引导镜像摘要前缀 | 启动证据 |
| --- | ---: | ---: | ---: | ---: | --- | --- |
| full | 20 | 215 | 6 / 14 | 46 | `ce1444f06ecf` / `e6afafd86e57` | [Web](https://github.com/cocofhu/grasp/actions/runs/52256051580/job/161598373652) |
| development | 19 | 215 | 6 / 14 | 46 | `8828587c73b0` / `f4d6b838f19e` | [Web](https://github.com/cocofhu/grasp/actions/runs/52256051580/job/161598373729) |
| headless | 19 | 185 | 6 / 14 | 44 | `802073fb1e6a` / `071fe8c5f6f3` | [HTTP](https://github.com/cocofhu/grasp/actions/runs/52256051580/job/161598373803) |
| minimal | 13 | 154 | 4 / 7 | 35 | `31d3f951aa3a` / `f028b46ff2a4` | [HTTP](https://github.com/cocofhu/grasp/actions/runs/52256051580/job/161598373834) |
| core-only | 12 | 153 | 4 / 7 | 35 | `b41c4c6cc7ad` / `d4f1485e317c` | [HTTP](https://github.com/cocofhu/grasp/actions/runs/52256051580/job/161598373885) |
| without-page-harness | 17 | 191 | 6 / 14 | 44 | `12e0f0efe9ee` / `50c4f4ea2256` | [Web，拾取脚本 404](https://github.com/cocofhu/grasp/actions/runs/52256051580/job/161598373800) |
| web-without-artifact | 14 | 166 | 4 / 7 | 35 | `8229b19ba0ed` / `ad5f605af0ba` | [Web，移除产物](https://github.com/cocofhu/grasp/actions/runs/52256051580/job/161598373593) |
| web-without-artifact-with-reference | 17 | 192 | 5 / 8 | 41 | `9b75be56d191` / `e48d7c9d7f1a` | [Web，仍有引用](https://github.com/cocofhu/grasp/actions/runs/52256051580/job/161598373593) |
| without-ssh-gateway | 19 | 214 | 6 / 14 | 46 | — | 仅清单 |
| without-desktop-browser | 18 | 209 | 6 / 14 | 46 | — | 仅清单 |
| web-without-extensions | 14 | 180 | 5 / 13 | 40 | — | 仅清单 |
| github-only-reference | 14 | 156 | 5 / 8 | 35 | — | 仅清单 |
| reference-first-codex | 15 | 176 | 6 / 14 | 40 | — | 生成器夹具 |

[构建脚本](../../scripts/build-profile.py) 在临时副本中物理删除未选插件，比较裁剪前后产品清单和 OpenAPI，检查依赖、符号及嵌入资源。[启动探针](../../scripts/startup_probe.py) 比对 Server、Gateway、Runtime 与镜像标签，核对进程命令行和健康接口版本。[安装脚本](../../scripts/real-backend-smoke.py) 先验证有无关表的测试库被拒绝且原行不变，再确认两个业务库为空。Gateway 就绪并通过鉴权能力查询后启动 Server。

- Web 经浏览器初次设置、登录、重放建项目请求、检查保留页面。无 Web 时经 HTTP 提交两次相同请求，只得到一个项目，检查所选路由，首个项目会话进入 `running`。这一步没有验证模型回复。
- 诊断沙箱使用空卷，核对本池清单、Git 输入、Runtime、`/runner` 登记、登录 200、桥接探测与旧身份拒绝。只提供旧配置时，Server、Gateway 和空卷启动器均拒绝启动。下载请求和进程日志未出现 `/sandbox-inject/`、`/_grasp/runtime`、`/_grasp/runner`。

复现时只用隔离 Linux 测试环境、本地 Docker 和空目录。按 [CI 安装步骤](../../.github/workflows/ci.yml) 准备 Python 3 虚拟环境和 Chromium 系统依赖。每个选择使用独立输出目录，保留脱敏的 `build` 行和检查结果。

```bash
set -euo pipefail
out=$(mktemp -d)
python3 -m venv "$out/env"
"$out/env/bin/pip" install 'moto[server]==5.2.7'
export PATH="$out/env/bin:$PATH"
(cd web && npm ci --no-audit --no-fund && npx playwright install-deps chromium)
env -i PATH="$PATH" HOME="$HOME" python3 scripts/test-startup-probe.py
for p in full development headless minimal core-only without-page-harness \
         web-without-artifact web-without-artifact-with-reference; do
  env -i PATH="$PATH" HOME="$HOME" python3 scripts/build-profile.py "$p" \
    --output "$out/$p" --verify --smoke
done
```

## 本地复核结果

Ubuntu 22.04.5 amd64，Go 1.26.12，Python 3.10.12，Node 24.24.0，npm 11.21.3，Compose 5.8.1。本次只用隔离的测试进程和临时目录，未重复 Docker 全栈安装或 MiniInfra 演练。

| 本地检查 | 结果与未测项 |
| --- | --- |
| 配置与构建 | 启动探针 6 项、四个生成器检查、架构、枚举、插件组合、OpenAPI、路由与 MCP 注册测试通过。full Server 用 `go build -trimpath` 构建，SHA-256 前缀 `ab26e0e8cd57`，`go version -m` 未见 SQLite。 |
| 空库与工具幂等 | SQLite 测试库和临时 PostgreSQL 16.16 的快照、登记及发送通过。迟到重放 A 仍为 v1，B 保持 v2，C 生成 v3。PostgreSQL 同号并发登记 16 次仅一条回执。发送中断后重试，5 字节只读取一次，当前 v3 时已交付的仍是 v1。未配置 MySQL，本地对应子项跳过。 |
| Gateway 与 Runner | 临时 PostgreSQL 16.16、Redis 7.4.12。Gateway lint、vet、覆盖率 90.0% 通过。验证本池控制、单次转发、过期归属拒绝、启动绑定、HTTP/WS 预览与受控 CDP。竞态仅覆盖 Link、Runner 的 `internal/daemon` 和 Gateway 配置定向用例。 |
| Agent 与文档 | 受控端点与矩阵的 Node 53 项、Python 21 项通过。文档资源测试 5 项、轻量构建 836 页、npm 审计通过。未在本地调用厂商服务或构建完整漫画资源。 |

本地初跑时，Git 2.34.1 不支持 `--since-as-filter`，换临时 Git 2.39.5 后统计测试通过。插件组合与其他构建并行时触及默认 10 分钟超时，改用临时 Go 缓存、减少并行构建并设置 `-timeout=35m` 后，测试用时 142 秒通过。Gateway 缺少测试实例时覆盖率为 36.0%，接入上述临时实例后达到 90% 门槛。测试实例已回收，没有遗留失败项。

### H11、工具与数据

- 对照 [#1845](https://github.com/cocofhu/grasp/issues/1845) 和 [#1930 的删除清单](https://github.com/cocofhu/grasp/pull/1930)，[Identity](../../plugins/identity/routes/routes.go) 挂载时绑定公钥处理器。[生成装配](../../cmd/grasp/plugins_gen.go) 把仓库、Agent 目录和通知直接交给 Projects、Agent、Conversation 各自的路由。HTTP 仍有 17 项构造输入，目录供预览和安装包使用。13 组都保留公钥 3、仓库 5、Agent 11、通知 3 条路由。与 full 相比，without-ssh-gateway 只少 `GET /api/ssh-gateway`。
- [MCP](../../plugins/mcp/plugin.go) 构造接收审计记录器，连接时绑定会话授权源。`Host.ToolInputs()` 仍由生成的注册代码消费。[完整工具表](../../plugins/mcp/host/tools_gen.go) 从 H11 时的 15 项变为 14 项。移除 `write_artifact`、`upload_file_artifact`、`upload_image_artifact`、`read_artifact`、`send_file`，增加 `register_artifact`、`get_artifact`、`share_artifact`、`list_handoff_targets`。原有 `pin_artifact`、`list_artifacts`、`send_artifact` 与前三个新增产物工具合计 6 项。[重启测试](../../internal/e2e/restart_reattach_test.go)在初始化和再次登录后核对 Assistant 默认授权的 11 项工具。
- 登记使用 Runner 工作区路径和操作号。发送可用路径或指定 ID 与版本，同轮同号重试只交付一次。取用与分享绑定版本，列表按可读版本合并来源并在分页前检查引用权限。无 Artifact 时保留两种交接目标，省去产物参数。独立选中 Reference 仍有 `read_reference`。对照[中英文工具快照](../../plugins/mcp/host/testdata/tool_schemas)，包括无产物交接的 `task-only-handoff`。
- [Server 部署配置](../../plugins/storage/settings/settings.go) 允许 PostgreSQL 和 MySQL，默认 PostgreSQL。[Gateway 校验](../../sandbox-gateway/gateway/internal/config/validation.go) 只接受 PostgreSQL，Compose 分库。SQLite 由[测试辅助包](../../internal/databasetest/sqlite.go)注入，用于开发测试和快照。根 `go.mod` 保留 SQLite 驱动，与 H11 相比新增 `go-sqlmock`，`x/sys` 变为直接依赖。13 组 Server 的包依赖均无 SQLite、sqlmock 和仓库根 `internal/` 包。Gateway、Runner 的可执行入口也没有 SQLite 依赖。
- 每组的 [SQLite、MySQL、PostgreSQL 表定义](../../plugins/storage/database/testdata/schema) 投影到同一组表名。检查 `grasp_bootstrap`、随 Artifact 选择的 `artifact_versions` 和只在 Web 与 Page Harness 同选时保留的 `embed_sessions`。投影检查不启动数据库。实际空库快照另由 `TestSchemaSnapshot` 对照，未更新 golden。

复核上表时在根目录执行以下命令。生成器只在临时副本中写入选择结果。对照 `profile.json` 的 Routes 与 `openapi.json` 时要应用各级 `servers` 的路径前缀。对照 Tools 与每行 `register` 的工具名及顺序。用 [verify_packages](../../scripts/build-profile.py) 复查包依赖。需要 Bash、jq 和 Go。

```bash
set -euo pipefail
work=$(mktemp -d)
mkdir "$work/src"
git archive HEAD | tar -x -C "$work/src"
(
  cd "$work/src"
  go build -o "$work/plugins" ./cmd/gen-plugins
  go build -o "$work/coding" ./cmd/gen-codingtools
  selections=(profiles/*.yaml internal/buildmanifest/testdata/web-without-extensions.yaml
    cmd/gen-plugins/testdata/{core-only,without-ssh-gateway,without-desktop-browser,without-page-harness}.yaml
    cmd/gen-plugins/testdata/{github-only-reference,web-without-artifact,web-without-artifact-with-reference,reference-first-codex}.yaml)
  for m in "${selections[@]}"; do
    d="$work/$(basename "$m" .yaml)"
    "$work/plugins" -manifest "$m" -product "$d" -schema-dir "$d/schema"
    "$work/coding" -manifest "$m"
    cp plugins/http/router/mounts_gen.go plugins/mcp/host/tools_gen.go cmd/grasp/{plugins,services}_gen.go "$d/"
    go list -deps ./cmd/grasp | sort > "$d/deps.txt"
    echo "$m"
    python3 - "$d" <<'PYTHON'
import json, runpy, sys
from pathlib import Path
d = Path(sys.argv[1])
product = json.loads((d / "profile.json").read_text())
deps = (d / "deps.txt").read_text()
runpy.run_path("scripts/build-profile.py")["verify_packages"](product, deps)
assert "sqlite" not in deps.lower() and "sqlmock" not in deps.lower()
tables = [{line for line in f.read_text().splitlines() if line.startswith("table ")}
          for f in (d / "schema").glob("*.golden")]
assert len(tables) == 3 and tables[0] == tables[1] == tables[2]
PYTHON
    jq '[.Plugins,.Routes,.Tools] | map(length)' "$d/profile.json"
    grep -c 'register("' "$d/tools_gen.go"
    grep -c '^table ' "$d"/schema/*.golden
  done
)
```

### 配置与通信边界

| 路径 | 复核依据与判据 |
| --- | --- |
| 用户 → Server | 浏览器用 HTTP(S) 和 WebSocket。Docker 共享部署只让边缘代理访问 8080。预览按已登记的应用端口开 Application 流。本地 `TestPreviewApplicationStreams` 覆盖路径及子域两种地址的 HTTP 和 WS 回显、未登记端口拒绝。 |
| Server → 本池 Gateway | [Compose](../../compose.release.yaml) 的 `GRASP_SANDBOX_POOLS` 对应 `sandbox.pools`，按池 ID、`control_url` 和 `api_key_env` 选择私有 HTTP(S) 控制入口。示例 8090，开流用 HTTP/1.1 Upgrade，副本间最多转发一次。 |
| 沙箱启动 | 沙箱凭短授权从本池 8091 下载。Gateway 从 Server 私有 8092 读取。两者独立于用户和工具入口。展开发布与开发 Compose 后核对池地址，并确认 `GRASP_SANDBOX_RUNNERS`、`GRASP_RUNNER_SERVERS` 和 `GRASP_RUNTIME_SERVERS` 等旧变量未注入。 |
| Runner → 本池 Gateway | 一条出站 WSS，`grasp-stream-v2`。Docker 登记在 18443。[Kubernetes 示例](../../sandbox-gateway/deploy/k8s/stack.example.yaml) 使用 `wss://sandbox-gateway.grasp-system.svc:8444/runner`，Pod 代理终止 TLS 后只把该路径转到 8093。 |
| Runner → Server 的例外 | [独立监听](../../plugins/http/router/runner.go) 默认 8094。平台 MCP 与产物流共用按轮授权的 `POST /mcp/sessions/:sessionId`，选中 `reference/artifact` 才增加 `GET /mcp/sessions/:sessionId/references/:refId`。拒绝用户 API、控制、聊天、预览和包读取。核对 `TestRunnerRouteSelection`、`TestRunnerRequiresTurn`，网络命名空间的隔离证据见下方 A8。 |
| 命名流 | [服务号 1–9](../../sandbox-gateway/link/service.go) 与 [API 表](../../sandbox-gateway/gateway/docs/API.md#project-services) 一致。仅 Application 传非零端口。Server 仅为 Session 保留进程内回环监听。Turn 用稳定操作号启动或观察，Terminal 单独计入交互。CDP 发现与升级分别开 Browser 流，由 [Runner](../../sandbox-gateway/sandbox/internal/daemon/runtime.go) 连接沙箱内 Chromium。 |

定向复现用默认 full 选择。先给 `TEST_POSTGRES_DSN` 和 `TEST_REDIS_URL` 配置独立测试实例。三库全跑还需 `TEST_MYSQL_DSN`，准备方法见 [AGENTS.md](../../AGENTS.md)。检查 `-v` 中各子项的通过或跳过状态。

```bash
go run ./cmd/gen-configdoc -out docs/reference/CONFIGURATION.md -check
go run ./cmd/gen-plugins -check
go run ./cmd/gen-codingtools -check
go run ./cmd/gen-errcodes -check
python3 -B scripts/test-startup-probe.py
bin=$(mktemp -d)
go build -trimpath -o "$bin/grasp" ./cmd/grasp
go version -m "$bin/grasp"
(cd sandbox-gateway/gateway && go list -deps ./cmd/server)
(cd sandbox-gateway/sandbox && go list -deps ./cmd/backend)
go test ./cmd/gen-plugins ./internal/buildmanifest ./internal/openapi ./cmd/grasp/config ./cmd/grasp/serverschema -count=1
go test ./plugins/http/router ./plugins/mcp/host -run 'RoutesContract|RunnerRouteSelection|RunnerRequiresTurn|ProductionToolRegistry|DeselectedTools|ToolSchemasMatchGolden' -count=1
go test ./plugins/http/handlers ./plugins/preview/... ./plugins/sandbox/gateway ./cmd/grasp -run 'SSHKey|M4Repository|M4Agentcatalog|Notification|PreviewApplication|DesktopStream|RemoteRecreation|RuntimeHTTP|DesktopBrowserControl|CompiledRuntimeBindings' -count=1
go test ./plugins/artifact ./plugins/storage/database -v -count=1 -run 'Registration|SendArtifact|GetArtifact|ReadablePage|ArtifactDelivery|DeploymentDatabase|RejectsPreviousSchema|SchemaSnapshot'
(cd sandbox-gateway && ./scripts/cover-check.sh gateway 90)
(cd sandbox-gateway/gateway && go test -race ./internal/config -count=1 -run 'DatabaseDriverSelection|RemovedEnvironmentNames|ReplicaEnvironment|ListenerSettingsRejected|EnvironmentRejectsTypos')
(cd sandbox-gateway/link && go test -race ./... -count=1)
(cd sandbox-gateway/sandbox && go test -race ./internal/daemon -count=1)
```

## 复用的 GitHub 作业

以下为本次读取的 [#1967](https://github.com/cocofhu/grasp/pull/1967) 日志。复现入口假定从同一提交构建，环境变量只指向本轮临时依赖。命令对应工作流中的测试步骤，无需重跑远端任务。

| 证据 | 环境与复现入口 | 观察结果 |
| --- | --- | --- |
| [Server 镜像](https://github.com/cocofhu/grasp/actions/runs/52256051580/job/161598373686) | [ci.yml](../../.github/workflows/ci.yml) 的 `server-image`，以仓库根为上下文构建 `deploy/grasp/Dockerfile` | 构建通过，manifest 前缀 `63ee364250ce`，未发布。 |
| [Server](https://github.com/cocofhu/grasp/actions/runs/52256051375/job/161598283255) | [ci-server](../../.github/workflows/ci-server.yml)，PostgreSQL 16.16、MySQL 8.4.13、Redis 7、Moto。设置独立的 `TEST_POSTGRES_DSN`、`TEST_MYSQL_DSN`、`TEST_REDIS_ADDR`，运行 `python3 scripts/check-cluster.py`、`go test ./...`、`python3 scripts/check-postgres-ha.py`、`python3 scripts/check-object-store.py` | 三库测试包、提升与恢复、对象存储检查通过，核心覆盖率 90.1%。日志列出 MySQL 和 PostgreSQL 的断连与进程退出、Redis 恢复与空库重启。快照随数据库包运行，日志未逐个打印快照子项。 |
| [核心](https://github.com/cocofhu/grasp/actions/runs/52256051580/job/161598373717)、[HTTP](https://github.com/cocofhu/grasp/actions/runs/52256051580/job/161598373810)、[其余包](https://github.com/cocofhu/grasp/actions/runs/52256051580/job/161598373904) | `ci.yml` 的 `go-race`，根模块按包分三组执行 `go test -race -count=1 -timeout 25m`，核心另重复 20 次异步回归 | 三组通过，包括消息回执、并发交接与重启重放。[Gateway](https://github.com/cocofhu/grasp/actions/runs/52256051580/job/161598373958)、[Link](https://github.com/cocofhu/grasp/actions/runs/52256051580/job/161598373692)、[Sandbox](https://github.com/cocofhu/grasp/actions/runs/52256051580/job/161598373721) 作业因路径过滤没有执行竞态步骤。 |
| [Agent 切换](https://github.com/cocofhu/grasp/actions/runs/52256051466/job/161598283749) | [ci-agent-e2e](../../.github/workflows/ci-agent-e2e.yml)，Ubuntu 24.04、Go 1.26.12、Node 24、Docker。构建两层测试镜像、Server、Gateway 和 Runtime 后，运行下方切换命令 | 逐条统计得到单会话、单沙箱 87 轮。57 条 switch 包含首次选择及 56 个不同工具间的有向组合，另有 16 条 effort、14 条 model。后续轮次通过 `get_history` 取回原始任务并读写同一工作区的 `checkpoint.txt`。 |
| [PR 重启](https://github.com/cocofhu/grasp/actions/runs/52256051479/job/161598284022)、[分支重启](https://github.com/cocofhu/grasp/actions/runs/52256043604/job/161598259816) | 按 [e2e-restart](../../.github/workflows/e2e-restart.yml) 构建三镜像并设置镜像变量、受控 `GRASP_RESTART_MODEL_URL`。执行 `go test -tags e2ereal ./internal/e2e -run '^TestRestartReattach$' -v -count=1 -timeout 45m` | 主用例分别用时 143.68 秒和 136.20 秒。同一项目两条聊天的 OpenCode 命令在 Server 停机期间存活。重启后沙箱不变，核对各自回执、回复及只写一次的标记文件。 |
| [Web](https://github.com/cocofhu/grasp/actions/runs/52256051526/job/161598284244)、[浏览器](https://github.com/cocofhu/grasp/actions/runs/52256051526/job/161598284598) | [ci-web](../../.github/workflows/ci-web.yml)，在 `web/` 安装依赖及 Playwright 浏览器，执行 `npm test -- --coverage` 和 `npm run test:e2e:ci` | 单元 3,435 通过、4 跳过，行覆盖率 90.02%。浏览器 277 通过，含直接预览、选取元素和流式回复。 |

**Agent 覆盖边界**　以[实际矩阵](../../sandbox-gateway/scripts/agent-e2e-matrix.json)及每条记录的 `mode` 为准。原生 CLI 是 Claude Code 2.1.358、CodeBuddy（安装日志未打印版本）、Codex 0.180.0、DeepSeek Harness 0.2.1-rc.2、OpenCode 1.19.6，使用受控模型端点，测试镜像 ID 前缀 `de80391e7246`。Cursor 使用平台 SDK 替身，Kimi Code、Trae 使用平台协议替身。镜像中安装了某个 CLI 也不能据此认定该轮用了原生 CLI。

按 [Agent 作业的构建步骤](../../.github/workflows/ci-agent-e2e.yml) 准备 `RUNNER_TEMP` 下的文件、测试镜像与 Moto 后，在仓库根目录执行。保留脱敏的 `report.json`，核对各条记录的会话、沙箱、执行模式和方向，不传 `--tools`。

```bash
python3 sandbox-gateway/scripts/test-agent-switching.py \
  --server "$RUNNER_TEMP/grasp-agent-server" \
  --gateway "$RUNNER_TEMP/grasp-agent-gateway" \
  --runtime-bundle "$RUNNER_TEMP/grasp-agent-runtime/sandbox-runtime.tgz" \
  --sandbox-image grasp-agent-e2e-sandbox:ci \
  --output "$RUNNER_TEMP/agent-e2e-artifacts"
```

## 维护者实测与复现路径

### 前端条件测试

[维护者在 `5ac65751e` 的独立补测](https://github.com/cocofhu/grasp/issues/1883#issuecomment-8145293314)覆盖了 Web 作业跳过的 4 项。以下两组都用 Node 24 和锁文件依赖，在对应副本的 `web/` 中执行，结果与上表的 GitHub 检查分开计数。

- 完整产品安装 Playwright Chromium 1228 后执行 `npx vitest run collapsedReplySpacing.test.ts`。同文件 6 项通过，其中 1 项为需要浏览器的布局实测。
- 在独立副本用 `web-without-artifact` 生成清单、工具和模式，按构建脚本裁剪源码并确认产物插件目录已移除。下列命令选中 3 项，全部通过，另 77 项未选中。

```bash
npx vitest run ConversationPane.test.ts ChatUserMessage.test.ts ReviewShell.test.ts \
  -t 'keeps historical filenames|restores a stale artifact drawer|keeps referenced @labels as text'
```

### 隔离、交接和故障恢复

以下结果来自 [#1883 本轮记录](https://github.com/cocofhu/grasp/issues/1883#issuecomment-8144863391)、[A8 独立复验](https://github.com/cocofhu/grasp/pull/1967#issuecomment-8144330183) 与 [#1967 同步后验证](https://github.com/cocofhu/grasp/pull/1967)。表内命令供独立环境复现，变量和前置构建沿用链接中的步骤。服务器故障与双池演练由维护者执行。

| 环境 | 复现入口 | 通过判据及本轮结果 |
| --- | --- | --- |
| A8，隔离 PostgreSQL 16、Redis 7、测试对象存储、打包 Runner 与 Linux 网络命名空间 | 按 [#1967 复现步骤](https://github.com/cocofhu/grasp/pull/1967) 配置独立的 `TEST_POSTGRES_DSN`、`TEST_REDIS_ADDR`，并将 `GRASP_RUNTIME_BUNDLE` 指向本次构建的 `sandbox-runtime.tgz`。运行 `GRASP_RUNNER_NETNS=1 go test -race -v ./cmd/grasp -run 'TestIsolatedRunner(GetArtifact\|SendArtifact\|Registration\|History)\|TestRunnerHandoffVersions\|TestRunnerPinnedReference' -count=1` | 定向竞态 218 次、前端 337 项、浏览器 32 项通过。仅转接本池与受限工具入口，用户和控制端口不可达。登记、发送、读取和历史各两轮，固定版本可读、撤权后 404。两个独立操作号发送同一 v1，重试后仍为两个不同的 `deliveryId`。 |
| [K3s 1.33.5 双副本](../../sandbox-gateway/deploy/k8s/README.md) | `python3 -B scripts/test-k8s-probe.py`、`python3 -Bu scripts/k8s-smoke.py --airgap-images "$K3S_IMAGES"` | 6 项探针通过，`TestLiveRunnerWorkspaceResume` 114.39 秒。注入 504，延迟原创建并丢弃 201，另一副本接管原 Pod/PVC。冷恢复换卷，滚动重启后文件和元数据保持一致。初建和冷恢复各一次 Deployment POST，分配、工作负载、PV 清零。 |
| [自托管 E2B 标准模板](../../sandbox-gateway/deploy/e2b/recovery.md)（[#1958](https://github.com/cocofhu/grasp/pull/1958)） | 依次给 `scripts/e2b-recovery-smoke.py` 传 `--case wake`、`--case connect`、`--case auto`，使用 `--embed-template` 和 `--gateway-ip` | 创建/暂停/连接请求分别为 1/1/1、1/1/2、1/1/1。暂停回执丢失后 16.2 秒自动确认。恢复原实例，文件摘要及 `700:0:0` 一致，运行、暂停、恢复记录清零。 |
| [K3s + Firecracker 双池与双入口](v5-isolation.md) | `scripts/v5-smoke.py` 使用 `--k3s` 和 `--embed-template` 分别执行 `--case routing`、`--case entries` | 单入口切换默认池、双入口隔离合计写 4 次、读回 13 次。初始及两次 Gateway 切换后核对授权、发现、新建与已有会话交接、Redis 和 MinIO。交接使用受控目标 CLI，两组清理通过。 |
| 会话与队列，独立 PostgreSQL、MySQL、Redis、对象存储 | [分布式存储检查](../../scripts/check-cluster.py)，另在 `sandbox-gateway/gateway` 运行 `go test -count=1 -v ./internal/service -run '^TestTurn(Stream\|Delivery\|Process)Handoff$'`，配置独立 PostgreSQL 和 Redis | 常规测试 427 项通过。数据库断连、任务进程退出、Redis 恢复与空库重启、S3 队列、流式输出、交付和进程接管另行通过。评论未附 427 项逐条命令，所列入口用于复查关键序列。 |

**证据限制**　未在最终文件树重做跨副本有头桌面实测，[#1966 的录像与重建结果](https://github.com/cocofhu/grasp/pull/1966#issuecomment-8140165141) 仅作前序对照。网络隔离限于测试拓扑，未验收生产防火墙。没有对既有实例部署、迁移或清库。
