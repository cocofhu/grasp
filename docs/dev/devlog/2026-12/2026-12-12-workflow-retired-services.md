# 2026-12-12 清理会话切换后失去调用方的工作流服务

- 日期为 2026-12-12。
- 范围包括 `server/internal/{models/nodereg,sandbox/api,sandboxops,preview,handlers,prompts,runtime}`、`server/cmd/server`、`server/modules` 和 `docs/dev/agent-i18n.md`。
- 公开分享与旧执行器下线后，删除仍在装配的访客聊天服务、人工门禁上游产物解析、旧沙箱恢复目标和 Live 测试适配器。保留登录预览、历史 Live 表及 Solo 使用的配置目录读取锁。
- 对照 S9 的调用方和当前代码，移除 366 个失去消费者的提示词及两种语言的翻译，删除仅由旧执行器读取的 26 份文本样本。保留会话、历史工具及 Solo 的快照。
- 用 `rg` 复核引用。运行提示词来源哈希更新与普通校验，回归引擎、MCP、Solo 会话、预览、沙箱服务、处理器和架构测试。
