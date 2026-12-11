# 2026-12-11 守卫会话执行边界并启用默认路径

- 日期 2026-12-11
- 范围 `server/internal/archguard`、`server/internal/config`、`server/internal/sandbox/api`、`server/internal/preview/api`、重启端到端测试及配置文档。
- 引擎的会话执行包与过渡期调度文件从消费方会话端口调用执行层。Archguard 在生产导入图查找从这两个入口到网关管理包的路径，也检查调度文件从引擎字段取得的旧 runtime 提供器。负例覆盖直接访问和通过 runtime 间接访问。
- 预览的只读绑定类型使用独立的 API 包，避免预览引用启动配置时引入网关管理包。旧 `PreviewBinding` 名称继续引用同一类型，现有 Solo 消费方沿用原接口。
- `GRASP_SESSION_RUNS` 的缺省值改为 `true`，配置文件或环境可指定 `false`。运行创建时保存执行版本，已创建的运行按记录的执行版本继续。旧图在阶段一仍通过原执行入口运行。
- 先前的 S4 已合入原 ACP 回合恢复及沙箱配额等待。本步的 `TestRestartReattach/session_default` 清空环境覆盖，通过配置缺省值启用会话执行。 `legacy_opt_out` 显式关闭开关，两条路径继续核对原沙箱恢复。
- 仓库中非测试 Go 代码实测 `engine` 15,226 行，`runtime` 9,530 行，合计 24,756 行，含阶段一保留的旧代码。会话执行包 926 行，调度文件 256 行，会话端口 92 行。
- 用 `TestArchitecture` 和 `TestWorkflowSessionSandboxBoundary` 检查边界，分别对新执行包及调度文件运行 `go list -deps` 校验传递依赖。`TestWorkflowSessionExecutionDefaultsOn` 验证缺省值、YAML 和环境变量的优先级。默认工作流验收在 Docker 中从首页、手动运行和 `/v1` 发起。
