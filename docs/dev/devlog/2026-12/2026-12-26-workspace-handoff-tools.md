# 2026-12-26 工作区创建与助手交接由各自插件接收

- 日期　2026-12-26
- 范围　#1827，`plugins/projects/`、`plugins/agent-loop/`、`plugins/mcp/host/`、`plugins/http/handlers/`、`cmd/grasp/`
- 做了什么　Projects 校验 `workspace_create` 的仓库选择并返回工作区回执。Agent Loop 校验 `agent_handoff` 的助手名、任务和工作区模式，沿用新会话与首问的事务。移除 MCP 宿主的工作区专用入口和按工具名分发的逻辑，重新生成装配代码。
- 为什么　两项授权可以独立授予。源会话决定当前项目和工作区，重试按工具与源会话区分。创建独立副本时先查回执，再校验助手和模型，避免无效交接留下工作区。
- 如何验证　运行 `go test ./cmd/grasp -run '^TestCompiledWorkspaceAndHandoff$' -count=1`，通过真实插件装配和 MCP RPC 检查重放、冲突、授权及无效目标后的工作区、会话和请求记录数，沙箱和模型进程使用测试替身。运行 `go test ./plugins/agent-loop/execution/session -run 'Handoff|WorkspaceTools' -count=1` 检查并发、回滚与恢复。用 `go run ./cmd/gen-plugins -check` 检查生成结果，并在临时目录运行 `python3 scripts/build-profile.py minimal --output "$tmp/minimal" --verify` 验证裁剪构建。
