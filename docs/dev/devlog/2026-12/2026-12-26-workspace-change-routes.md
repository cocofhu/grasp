# 2026-12-26 工作区差异查询由插件独立装配

- 日期：2026-12-26
- 范围：`plugins/workspace-changes/`、`plugins/http/`、`plugins/projects/workspaces/api/changes/`、`plugins/agent-loop/project.go`、`cmd/grasp/`、`cmd/gen-plugins/`、`internal/plugintest/`、`docs/dev/feature-plugins.md`
- 做了什么：把读取器从采集观察器中分出。插件路由直接接收读取器和项目服务，挂载列表、刷新、文件三个处理器。每次请求通过原会话服务校验用户，依据会话确定工作区。只有刷新会连接通过归属检查的运行目录。移除 HTTP 的差异上下文、读取器字段和专用沙箱接口。
- 为什么：裁掉插件时，HTTP 不再持有差异查询依赖。共享目录的会话读取同一快照，独立 Worktree 只读取自己的记录。工作区创建、归档和恢复流程保持原样。
- 如何验证：运行 `go test ./plugins/http/handlers ./cmd/grasp -run 'TestWorkspaceChanges|TestRetainedWorkspaceHistory|TestCompiledRuntimeBindings' -count=1`，检查共享快照、Worktree 目录、跨工作区访问、错误用户和保留历史。用 `go test ./cmd/gen-plugins -run TestOptionalPluginCombinations/without-workspace-changes -count=1` 核对三个操作在产品清单和 OpenAPI 中的去留。在临时副本只从 full 移除 workspace-changes，重新生成后删除插件目录，再生成并构建。核对 Gin 路由并执行带登录凭据的请求，验证三个入口返回普通 404，消息读取仍为 200。运行会话独立执行和队列重启恢复测试。
