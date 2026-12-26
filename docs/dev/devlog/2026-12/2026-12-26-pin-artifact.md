# 2026-12-26（由 artifact 按 ID 和可选版本固定会话产物）

- 日期：2026-12-26
- 范围：`plugins/artifact`、`plugins/conversation`、`plugins/agent-loop`、`plugins/agent`、`plugins/mcp`、`plugins/http`、`web` 和相关生成清单、帮助文档。
- 做了什么：由 artifact 注册并执行 `pin_artifact`，复用文件引用和版本读取逻辑。会话在写入时再次核对归属、运行状态和工具授权。网页按 ID 区分同名文件，指定版本时读取相应内容，省略版本时跟随最新内容。移除了旧授权、工具和预览启动时的固定回调，保留 `set_preview`。
- 为什么：同名文件和后续修改都可能使按名称选择的内容发生变化。固定已有产物只需更新会话中的文件引用，应用入口和消息附件各自独立。
- 如何验证：运行 `go test ./plugins/artifact/... ./plugins/mcp/host ./plugins/http/handlers ./plugins/agent-loop/preview ./plugins/conversation/records/internal/store`，检查同名与历史版本、会话归属、令牌失效、应用入口和消息附件。运行 Web 组件测试，并在 `web` 目录执行 `npx playwright test e2e/conversation-workspace.spec.ts --project=desktop --headed --trace off --grep 'pinned revision beside' --timeout=90000`，验证切换两个同名标签和更新文件后仍显示固定版本。该场景使用真实界面和模拟接口。
