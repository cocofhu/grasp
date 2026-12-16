# 2026-12-11 工作流会话沙箱 purpose 审计

S4 工作树中，非测试 Go 代码共有 25 个文件引用 `SandboxPurposeSolo`。其中 `models/enums_sandbox.go` 有 1 条枚举声明和 1 条注释，其余 24 个文件有 34 处运行时引用。计划基线的 23 个文件与当前工作树有差异。下表覆盖当前工作树所有 36 处命中，行号取自 S4。

| 文件及行号（相对 `server/internal`） | 新工作流会话的行为 | 需要改 |
| --- | --- | --- |
| `models/enums_sandbox.go:60–61` | `solo` 表示会话拥有驻留环境。新工作流也由会话持有。 | 否 |
| `sandboxops/resident/sandbox_view.go:243` | IDE 和终端访问可唤醒自动暂停的环境。用户手动停止后需要显式恢复。 | 否 |
| `sandboxops/resident/sandbox_view.go:314` | SSH 查当前绑定会话的 `user_id`，放行运行发起人和管理员。普通成员得到与沙箱不存在相同的响应。 | S5 验证工作流绑定与原 SSH 通道，更新注释 |
| `sandboxops/resident/sandbox_view.go:368` | 桌面和代理拿到会话 ID 并应用会话访问规则。 | S6 为有审计的运行管理员复用同一访问判断 |
| `sandboxops/resident/language.go:17` | 运行环境的文案使用会话固定语言。 | 否 |
| `sandboxops/resident/sandbox_resident_start.go:57` | 启动失败后释放本次运行的 MCP 命名空间。 | 否 |
| `sandboxops/resident/sandbox_resident_start.go:100` | 启动期间记录被移除时，销毁临时容器并释放 MCP 命名空间。 | 否 |
| `sandboxops/resident/sandbox_resident_lifecycle.go:168` | 服务器重启后通过共同的会话连接逻辑重新连接原环境。 | 否 |
| `sandboxops/resident/sandbox_recovery_plan.go:28` | 回收后按会话原 Agent、已应用模型、语言和仓库凭据恢复。 | 否 |
| `sandboxops/resident/sandbox_resume_state.go:57` | 观测到提供方已暂停或退出时，恢复过程通知会话侧刷新状态。 | 否 |
| `sandboxops/resident/sandbox_ops_scope.go:136` | 回收和重连状态文案按会话语言渲染。 | 否 |
| `sandboxops/resident/sandbox_reclaim_state.go:104` | 自动回收保留对话状态，当事人主动停止则记为会话已停止。 | 否 |
| `sandboxops/resident/sandbox_removal.go:23` | 销毁会话沙箱会同步清理会话侧缓存和作用域。 | 否 |
| `sandboxops/run_residents.go:81` | 空闲回收读取 `SoloSession.KeepAlive`。旧运行的开关写在 `Run.KeepAlive`。 | S6 运行窗格使用会话的保持运行控件和状态 |
| `sandboxops/scope.go:26` | MCP 的释放标识为真实 RunID，切换 Agent 不释放整个运行命名空间。 | 否 |
| `sandboxops/recovery_sweep.go:59` | 定时扫描继续完成跨重启的主动暂停。 | 否 |
| `sandboxops/recovery_sweep.go:123` | 崩溃发生在保存后的释放期间时，恢复扫描收尾并刷新会话状态。 | 否 |
| `sandboxops/recovery_sweep.go:168` | 沙箱观测结果只纠正正在启动或停止的会话状态。运行节点由引擎恢复。 | 否 |
| `sandboxops/startup_reconcile.go:48` | 重启清理将新运行沙箱与个人 Solo 沙箱按同一规则接管。 | 否 |
| `sandboxops/workspace_changes.go:42` | 工作区快照以会话 ID 和恢复代次归档，底层索引范围与个人 Solo 一致。 | S6 运行窗格读取会话工作区 |
| `sandbox/internal/store/recovery.go:73` | 记录层提供会话 ID 给语言解析。 | 否 |
| `sandbox/internal/store/solo_runtime_reads.go:14` | 会话资源必须匹配沙箱 ID、会话 ID 和 purpose。 | 否 |
| `sandbox/internal/store/solo_runtime_reads.go:20` | 运行绑定的沙箱可按真实 RunID 查找，用于会话基础设施。 | 否 |
| `sandbox/internal/store/solo_runtime_reads.go:30` | 新运行恢复要求 RunID 与会话 ID 同时匹配，跳过清理中的驻留环境。 | 否 |
| `sandbox/internal/store/live_residents.go:59` | 正在启动、停止或恢复的工作流沙箱进入会话回收扫描。 | 否 |
| `sandbox/internal/store/live_residents.go:64` | 正在运行的工作流沙箱计入会话驻留统计和容量。 | 否 |
| `sandbox/internal/store/live_residents.go:94` | MCP 按真实 RunID 读取当前会话沙箱关联。 | 否 |
| `sandbox/internal/store/solo_route.go:18` | Agent 切换按当前 profile、purpose 和沙箱状态核对后更新同一条记录。 | 否 |
| `sandbox/internal/store/workspace.go:15` | 会话工作区只解析该会话拥有的环境。 | 否 |
| `sandbox/preview_records.go:28` | 记录投影标明工作流驻留环境也受会话约束。 | 否 |
| `sandbox/preview_records.go:60` | Solo 预览只指向会话当前绑定的沙箱。工作流画布的逻辑节点需要单独解析到这个绑定。 | S7 解析运行节点并提供独立票据，沿用当前绑定检查 |
| `soloflow/resident_recovery.go:140` | 保留会话工作区恢复、模型连接重新就绪和主动停止检查。 | 否 |
| `soloflow/resident_open.go:98` | 新运行创建记录时使用 `solo`，以 RunID 和会话 ID 认领环境。 | 否 |
| `soloflow/resident_agent.go:27` | 换 Agent 进入已有的 `Reprime` 和失败回滚流程。 | 否 |
| `soloflow/resident_route.go:133` | 选择模型沿用会话的串行化和仓库凭据校验。 | 否 |

选择沿用 `SandboxPurposeSolo`。会话负责驻留环境，RunID 标识工作流和产物，StateRun 标识每次节点访问。登录入口绑定发起人，API Key 入口绑定密钥创建者。历史密钥无创建者时继续用系统标识，管理员仍可访问。

S5 范围包括 `server/internal/sandboxops/resident`、`server/internal/sshgateway`、`server/cmd/server`、运行审计和中英文 SSH 帮助。SSH 网关在沙箱连接成功后记一条 `run.ssh`，记录真实账号、沙箱 ID 及关联运行。核对 Run.SessionID 与沙箱 ThreadID 后才记账，避免把个人 Solo 或历史驻留环境关联到某次工作流运行。

`TestWorkflowSSHAuthorizesTheBoundSessionOwner` 验证发起人、管理员和普通成员的权限。`TestWorkflowSSHRecordsTheAccountAndRun` 验证两种身份的归属和个人 Solo 的审计范围。部署时仍通过 `ssh_gateway.admins_only` 选择是否仅向管理员开放 SSH。

Docker 实测 `run-5a9e86e8` 由非管理员创建的工作流 API Key 启动。发起人和管理员通过平台 SSH 网关在驻留环境执行 `id -un`，两次连接均与运行关联，另一位成员收到无权访问提示。SSH 回归通过 `-race`，服务端核心覆盖率为 90.0%，Agent E2E 87 项和双语文档构建通过。
