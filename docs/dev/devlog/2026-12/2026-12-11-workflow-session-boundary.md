# 2026-12-11 守卫会话执行边界并启用默认路径

- 日期 2026-12-11
- 范围 `server/internal/archguard`、`server/internal/config`、`server/internal/sandbox/api`、`server/internal/preview/api`、`server/internal/soloflow`、驻留沙箱和 ACP 客户端、重启端到端测试及配置文档。
- 引擎的会话执行包与过渡期调度文件从消费方会话端口调用执行层。Archguard 在生产导入图查找从这两个入口到网关管理包的路径，也检查调度文件从引擎字段取得的旧 runtime 提供器。负例覆盖直接访问和通过 runtime 间接访问。
- 预览的只读绑定类型使用独立的 API 包，避免预览引用启动配置时引入网关管理包。旧 `PreviewBinding` 名称继续引用同一类型，现有 Solo 消费方沿用原接口。
- `GRASP_SESSION_RUNS` 的缺省值改为 `true`，配置文件或环境可指定 `false`。运行创建时保存执行版本，已创建的运行按记录的执行版本继续。旧图在阶段一仍通过原执行入口运行。
- 切换前复核发现重启用例按 `run` purpose 查找沙箱。它现在分别执行默认会话路径和保留的旧路径。会话恢复用已保存的回合 ID 定位原 ACP 操作，收集原回合的终态和用量，保存会话回执。挂起的其他输入继续排队。新路径的 Docker 回归核对原工作区的副作用次数。
- 仓库中非测试 Go 代码实测 `engine` 15,170 行，`runtime` 9,530 行，合计 24,700 行，含阶段一保留的旧代码。会话执行包 926 行，调度文件 256 行，会话端口 92 行。
- 用 `TestArchitecture` 和 `TestWorkflowSessionSandboxBoundary` 检查边界，分别对新执行包及调度文件运行 `go list -deps` 校验传递依赖。`TestWorkflowSessionExecutionDefaultsOn` 验证缺省值、YAML 和环境变量的优先级。默认工作流验收在 Docker 中从首页、手动运行和 `/v1` 发起。
