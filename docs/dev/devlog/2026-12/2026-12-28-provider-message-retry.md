# 2026-12-28 保留模型回复和失败重试的边界

- 日期：2026-12-28
- 范围：sandbox-gateway/sandbox/internal/provider、plugins/sandbox/gateway/acp、plugins/conversation/web
- 做了什么：Pi 在助手消息结束时刷新剩余文本，Cursor 在模型调用结束时切换消息编号。服务端和浏览器在错误事件后重新开始一段回复。
- 为什么：工具可能在一句话中间更新，独立的模型回复以及错误后的重试仍须分段。
- 如何验证：运行六个适配器包、ACP 汇总、事件压缩、会话包和前端时间线、实时聊天测试，保留原有会话分段回归用例。
