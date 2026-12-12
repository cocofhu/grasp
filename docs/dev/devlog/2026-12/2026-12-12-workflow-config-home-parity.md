# 2026-12-12 工作流在启动与重连时使用相同的配置

- 范围为 `server/internal/sandboxops`、`server/internal/sandboxops/resident`、`server/internal/run/sandboxrecovery`。同步主干 #1725，保留其 Solo 配置目录、CodeBuddy 设置、测试和启动契约快照。
- #1700 的会话工作流和 Solo 共用启动器。Solo 也有产物运行 ID，工作流可能没有自定义变量。读取运行环境时同时判断数据库中是否存在对应的会话版运行，只有工作流在配置目录中保留完成和历史工具说明。
- 运行变量仍在 Agent 模板变量之后、凭据和模型绑定之前应用。冷恢复及重新连接均按保存的环境构建配置，避免仅设置 Recovering 的重建路径丢失运行变量。凭据键和平台保留键不能被运行变量替换。
- `TestWorkflowResidentConfigHomeParity` 覆盖无变量和 CodeBuddy staging 两组工作流，比较首启、冷恢复和重连的配置文件，确认运行专属工具及保留键。主干的 `TestReconnectRebuildsLaunchConfigHome`、`TestReconnectKeepsCodeBuddyStagingSettings` 和 `TestSandboxLaunchPreparedSpec` 原样通过。
