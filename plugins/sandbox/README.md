# 项目沙箱

[Sandbox](plugin.yaml) 为项目分配和恢复共享运行环境。所有构建配置都包含它。同一项目下的工作区可以共享沙箱，聊天进程、凭据和工具权限仍按会话隔离。关闭一个聊天时，其他聊天可以继续使用该环境。

[Register](plugin.go) 取得数据库、附件及备份存储、沙箱配额锁、用量记录、Agent 目录、凭据、模型绑定、仓库查询和 MCP。`Outputs` 提供注入包存储、登录中心、网关配置、沙箱管理服务工厂和对账入口。登录中心从 [Agent 的登录源](../agent/codexlogin/MODULE.md)获取不含刷新令牌的副本，并按凭据接收更新与撤销通知。注册时通过 `LoadDataPlaneKey` 读取 `sandbox.ssh_key_path` 指定的密钥，读取失败则终止注册。沙箱数量、空闲回收时间、内存及 Agent 无活动超时随发布生效。宿主在所有服务端插件启动后调用 `ConfigureGateway` 检查运行包并设置工作目录。

启动时会检查并修复沙箱内的配置目录。启用 [Artifact](../artifact/README.md) 后，Runner 可在当前轮授权内从绑定的工作区登记文件。`server.mcp_advertise` 指向 Runner 可达的独立工具入口，默认监听端口为 8094。新一轮的地址和授权经本池 Gateway 私有流交给 Runner。

[路由入口](routes/routes.go) 负责沙箱和桌面端点。[容量组件](web/components/sandbox/CapacityUsage.vue) 挂到 Identity 提供的资源设置位置，离开页面时撤销轮询。

[项目绑定](records/api/record/resident.go)同时核对项目 ID 和项目所有者。创建和恢复会话时由 Projects 提供可信的归属，不能用客户端传入的所有者覆盖。会话、预览和工作区操作共用这项核对，各入口还须验证自身的会话状态、工作区范围或运行租约。

## 项目成员使用终端与服务

项目所有者和有执行权限的成员可以在项目内打开 Shell。只读成员不能连接。普通沙箱列表、唤醒、停止、归档、SSH 和 IDE 仍由所有者管理。成员只能查询指定项目的终端目标并接入已运行的原实例，不能借此查看所有者的其他沙箱。关闭聊天后，信息面板分别显示聊天状态和真实的沙箱运行状态。所有者可在沙箱列表调整运行实例的保活设置。

[终端鉴权](../http/handlers/sandbox_terminal_access.go)在 WebSocket 升级前核对项目、成员、工作区和目标实例。授权成员的终端在建立连接后、每次输入前和空闲期间每 3 秒重新核对，授权失效、实例替换或核对失败会关闭连接。重连重新鉴权，不重放输入。[终端租约](manager/resident/sandbox_ops_terminal.go)与 SSH 共用跨节点活动记录，关闭终端释放租约。活动终端、用户接管桌面和运行中的服务会阻止自动休眠和项目归档。归档时在取得写租约后复查跨节点终端连接，桌面接管与续期也必须避开写租约。只看画面或指标不占用接管权限。

服务定义默认仅所有者可见，旧配置沿用这一默认值。所有者可通过服务接口设置 `shared`，允许有执行权限的成员使用。获准成员可查看状态和本配置的运行日志，启停和重启保存的版本。只有所有者可以新增、编辑、删除服务定义和调整可见性。服务接口对其他成员隐藏命令与环境配置引用，启动时按持久化的版本和运行 ID 核对，仅执行已保存的命令并记录操作者。Shell 仍能访问共享系统用户能读取的文件，服务输出也可能含有敏感内容。仅向可信成员授予执行权限。

内置桌面和浏览器 MCP 使用[会话标识](manager/resident_config.go)和[沙箱内操作锁](../../sandbox-gateway/sandbox/internal/desktop/input.go)协调输入，详见[桌面协议](../../sandbox-gateway/sandbox/docs/PROTOCOL.md)。同项目共享文件、桌面和 Chromium 登录状态。独立工作区不会隔离浏览器数据。

## 启动包

创建和恢复沙箱时，服务端将 Git 凭据目录、可选的配置目录和运行包写入安装专属的 S3 `bootstrap/` 目录。已有相同摘要的对象也要校验长度和 SHA-256。所有对象准备好后，服务端在沙箱记录中一次提交本次启动的下载授权。只有授权更新恰好写入一行且事务提交成功，服务端才会返回引用。授权有效期为 30 分钟。原副本退出后，本池 Gateway 可以经内部只读入口 `/internal/bootstrap/<ref>` 向其他副本读取同一份内容。每次读取都核对业务归属、有效期、撤权和摘要。

沙箱从本池 `/bootstrap/` 入口读取清单和指定文件。Gateway 以池、实例、分配身份和本次授权封装批次，其他池内副本可用共享记录验证。首次创建和冷恢复按 Git、可选配置、Runtime 的顺序校验，最后才切换运行版本。普通启动仅补充 Runtime，快照恢复直接继续运行。

恢复请求发出前失去写入权时，服务端撤销本次授权。创建或恢复请求发出后若响应丢失，服务端保留原授权至到期，以便已受理请求的沙箱异步下载原包。服务端不会因响应丢失自动重发启动请求。

[下载授权](records/internal/store/bundles.go)绑定项目、所有者和本次分配的凭据。下载时还要核对令牌和指定的摘要。对象缺失或损坏会导致下载失败。每次启动的授权独立撤销。相同内容可在同一个半小时清理窗口内共用对象，窗口结束后由定期巡检回收，包括未完成发布留下的对象。

## 从分配到恢复

1. [宿主](../../cmd/grasp/services.go) 将 Gateway 连接和安装标识交给 [OpenResidents](residents.go) 构造管理服务。业务层可调用 `ProjectSandboxInPool` 指定已授权的池。`ProjectSandbox` 使用默认池。每池的控制地址、凭据、可选 CA 和全局工作目录来自 `sandbox` 配置，容量和空闲策略来自安装设置。新建沙箱、恢复沙箱或生成会话 MCP 地址时，网关和会话服务都通过 `Inputs.Config.MCPAdvertise` 读取当前地址。
2. [AcquireProject](manager/resident/project.go) 为项目操作提供有期限的访问权。[会话桥接](manager/resident/session_bridge.go) 负责单个聊天的绑定、运行和关闭。Git 检出与工作区校验由 [Projects](../projects/README.md) 负责。
3. 宿主绑定工作区变更、会话和安装设置后，`Reconcile` 接入备份存储与保留策略，再通过[启动对账](manager/startup_reconcile.go)核实分配记录和运行环境。节点无法完整列出目标资源池时，应保留尚未确认缺失的记录。启动后宿主运行定期清理任务，退出时等待任务结束。

可选的 [SSH 接入插件](../ssh-gateway/README.md) 在项目恢复后通过 [SSHSessions](api/sshaccess/lease.go) 取得访问检查、租约和活动记录能力。

[SSH 转发连接](gateway/ssh_forward.go) 使用[共享工作区租约](manager/resident/sandbox_external_sessions.go)。续租失败会关闭连接。网关在底层连接设置早于租约到期的读写截止时间，进程恢复运行时也会先检查写入期限。

## 按问题找代码

- Gateway 连接与运行包分发见[网关](gateway/MODULE.md)。沙箱内的程序和镜像在[独立目录](../../sandbox-gateway/sandbox/README.md)维护。
- 分配状态见[持久化记录](records/MODULE.md)。恢复点的验证与清理见[归档恢复](manager/recovery_archive.go)，存储后端由 Storage 提供。
- 沙箱内 Agent 启动参数、文件交付与会话释放见[管理模块](manager/MODULE.md)。

## 沙箱列表与控制台

[浏览器入口](web/plugin.ts) 登记 `/sandboxes` 和 `/sandboxes/:id/console`。列表进入设置菜单，控制台按需加载。[请求客户端](web/api/sandboxesClient.ts) 负责沙箱操作。[公开组件和状态](web/contracts/)供会话与产物预览复用，包括终端、日志、桌面和暂停占位。跨插件获取桌面图像时使用 [useDesktopImage](web/contracts/useDesktopImage.ts)。

[OpenAPI](openapi/paths/) 定义沙箱和内置终端接口。沙箱信息面板保留浏览器 IDE 入口，由 [SSH 接入插件](../ssh-gateway/web/plugin.ts) 注册本地 IDE 入口和连接数。用户自己的 SSH 密钥由 [Identity](../identity/README.md) 管理。[浏览器词典](locales/) 维护列表、控制台、日志及[错误](errors.yaml)文案。运行时与网关的服务端提示见 [messages](messages/)。

## 边界与评审

普通列表通过[按归属筛选的查询](records/internal/store/records.go)只读取当前用户所属的有效项目记录。全局容量、启动对账与巡检仍可观察整池资源。持续连接的剪贴板操作会复核归属、实例和运行状态。容量准入复用 Identity 提供的策略和事务锁，会话关联通过 Conversation 提供的接口访问。

沙箱按项目共享，执行进程和工具授权按会话隔离。分配、恢复与释放由 Sandbox 维护。改动资源回收时，检查关闭一个会话能否保持同项目其他会话可用，以及未启用的插件是否仍向运行环境安装脚本。

## 验证

前端测试使用 [Web 工程](../web/README.md) 的依赖，首次运行前在仓库根目录执行 `npm --prefix web ci`。

在仓库根目录验证启动对账会保留其他安装拥有的沙箱。

```bash
go test ./plugins/sandbox/manager/resident -run '^TestStartupPreservesUnownedGuests$' -count=1
(cd web && npm test -- ../plugins/sandbox/web/views)
```

## 项目负载监控

Runner 在实例内每 10 秒采一次，最多保留最近 12 份样本。Linux 容器读取 cgroup v2 CPU 和内存工作集。带 E2B_SANDBOX_ID 的客户机读取 /proc。磁盘统计限独立挂载或客户机工作区卷，网络读取 eth0 计数差。仅在沙箱具备独立网络命名空间时使用网络速率。未知配额不显示百分比。项目内工作区共用同一份负载。

控制节点对运行中的项目通过既有 Gateway 打开 Metrics 流。Redis 租约和启动标识、序号过滤重复上报。短断线从缓冲重放。页面只读历史，关闭页面不影响采样，查询不会唤醒实例。旧 Runner 缺少该流时显示无数据。CPU、内存、磁盘及网络指标支持 ECharts 时间选择与缩放。时间戳使用 Unix 毫秒。

Redis 按安装与项目分区，保留最近 1 小时原始点。SQL 按 UTC 保存 1 分钟、5 分钟和 30 分钟聚合，分别保留 1 天、7 天和 30 天。按有效时长加权，保留原始峰值时间。

在仓库根目录模拟 100 和 1,000 个 Runner 同时重连。每个发送一条新样本并重发一次，随后读取两次历史。测试用 PostgreSQL 和 miniredis 校验去重和三个聚合周期，报告整批耗时、请求组耗时的第 95 百分位、分配量和 Redis 连接数。该测试不含生产网络、真实容器采样、截图、服务日志和聊天并发。

```bash
GOMAXPROCS=3 ./scripts/with-test-postgres.sh go test ./plugins/sandbox/manager/monitor -run '^$' -bench '^BenchmarkProjectMetricsBurst$' -benchtime=1x -benchmem -count=1
```

## 项目服务

项目页已移除「服务」页签，已有配置和运行中的进程不受影响。[项目服务接口](../projects/openapi/paths/projects.yaml)保留 `/api/projects/{projectId}/services`，可用 `GET` 列出服务，用 `POST` 管理配置、进程和日志。

如果已有服务引用了待删除的工作区或副本，沙箱插件会在删除弹窗中列出这些服务。所有者可停止服务，再逐个确认移除定义。组件重新读取列表并核实关联已清空后，所有者可以再次确认删除工作区。

所有者可为已就绪的工作区和仓库保存前台启动命令。服务列表只收录平台管理的进程，手动启动的应用继续按原有预览授权访问。定义保存在既有的 JSON 字段中。启动、停止和读取日志使用运行 ID 核对进程归属。收到不确定的结果后，先刷新核对运行状态，服务不会自动重启。

Runner 默认仅传入基础环境和可选的 `PORT`。所有者可选择引用 `sandbox.env` 中的应用运行模式。每次启动时，控制面和 Runner 只接受 `NODE_ENV`、`APP_ENV`、`RAILS_ENV`、`RACK_ENV`，有效值为 `development`、`production`、`test`、`staging`、`preview`。定义只保存引用。匹配值为空或 Runner 不支持该能力时禁用这类启动。其他配置、凭据和控制连接的环境变量不会通过该引用传入。请勿在命令或日志中写入密钥。

日志接口可读取当前和之前最多三次同一配置的运行记录。每次最多保留最近 64 KiB 的输出，按独立游标读取并对常见敏感字段做尽力遮盖。该次运行结束 1 小时后清除日志。日志只在 Runner 内存中保存，轮转、过期或更换 Runner 可能造成缺口。旧 Runner 仍提供最近一次运行日志。编辑服务后，新运行不继承此前日志。把私有服务改为共享不会向成员开放原私有日志。

编辑运行中的定义前请先停止服务。沙箱已完全停止或移除时，可直接编辑和移除定义，无需唤醒。离线编辑会清除旧运行回执。执行状态不明、清理未完成或恢复中的服务保留原回执，等待 Runner 核实状态。移除工作区前须先移除引用该工作区的服务定义。
