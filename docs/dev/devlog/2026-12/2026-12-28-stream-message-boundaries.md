# 2026-12-28 跨工具事件保留同一条回复

- 日期：2026-12-28
- 范围：sandbox-gateway/sandbox/internal/provider、plugins/agent-loop/internal/acpchunk、plugins/sandbox/gateway/acp、plugins/conversation/web
- 做了什么：把提供方消息 ID 带到增量、历史压缩和时间线中。工具独立更新，思考、插话和新消息保留边界。没有 ID 的旧记录在同一段内按原文续接。
- 为什么：工具状态更新可能落在链接或代码中间，强制分段会破坏 Markdown，折叠时只剩末尾片段。
- 如何验证：验证 Codex 增量及整条事件、历史压缩、Go 回复汇总和 Vue 实时渲染、折叠、展开及复制。
