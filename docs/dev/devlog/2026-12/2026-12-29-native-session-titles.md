# 2026-12-29 主聊和侧聊优先采用 Agent 已有的会话名

- 日期为 2026-12-29。
- 范围包括 `plugins/conversation`、`plugins/agent-loop`、`plugins/sandbox/gateway/acp`、沙箱的 `internal/provider` 和 `cmd/grasp/serverschema`。
- 新会话在用户文字正式发布后显示首句，最多 60 个 Unicode 码点。识别到常见凭据时跳过该候选。仅附件消息沿用默认名。当前聊天绑定返回的有效原生名称随回复保存一次。对话列表和打开的聊天复用会话详情刷新机制。
- Grasp 复用现有协议返回的名称，不启动模型起名任务，也不轮询 Agent 私有文件。主聊与侧聊使用同一套服务端规则，避免把引用材料、历史记录和系统前缀用作标题。
- 数据库新增 `conversation_auto_titles`。记录只属于允许自动命名的新会话，包含租户、会话和是否已采用首句。采用原生标题、手动改名或永久删除会话时同步清理。离线升级只建空表，已有标题保持原样。结构快照需要维护者审核 `schema-change`。
- 验证涵盖 SQLite、MySQL 和 PostgreSQL 的结构快照与增量升级、首句与原生标题优先级、旧绑定和子任务隔离、手动改名、会话重连、网页测试与文档构建。
