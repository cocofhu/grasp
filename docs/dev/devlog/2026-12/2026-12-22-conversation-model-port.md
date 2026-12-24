# 2026-12-22 清理会话模型选择接口

- 日期为 2026-12-22。
- 改动涉及 `server/internal/handlers/internal/ports/conversation.go` 和 `server/internal/conversationops/session/http_views.go`。
- 删除旧预览聊天遗留的模型上下文读取方法及端口声明。该方法已无调用者，当前会话模型设置和应用预览各自使用已有入口。
- 全仓检索调用点，编译服务端并运行会话和处理器测试。
