# 2026-12-26 会话插件接收提问与表单

- 日期　2026-12-26
- 范围　#1828，`plugins/conversation/`、`plugins/agent-loop/`、`plugins/mcp/`、`plugins/http/handlers/`、`cmd/grasp/`
- 做了什么　会话插件校验 `ask_question` 和 `ask_form`、提交待答内容并返回原有的英文结果。生成的装配代码注入 `agent-loop.store-interaction`，移除 MCP 宿主的写入回调和两条专用处理路径。显式传入的选项列表为空或含无效选项时拒绝整批提问。
- 为什么　丢弃部分选项会改变用户能回答的内容。提问与表单复用当前轮次的回复写入事务，检查令牌、活动轮次和认领状态，避免失效调用留下待答记录。
- 如何验证　运行 `go test ./cmd/grasp -run '^TestCompiledConversationInteractions$' -count=1`，通过真实注册的 MCP RPC 和 SQLite 核对合法提问、表单各写入一份，错误令牌、未授权、无效选项和已关闭会话均无写入。运行 `go test ./plugins/conversation/tools ./plugins/mcp/host/...` 核对工具契约，运行 `go run ./cmd/gen-plugins -check` 和 `python3 scripts/build-profile.py minimal --output "$tmp/minimal" --verify` 验证生成与裁剪构建。
