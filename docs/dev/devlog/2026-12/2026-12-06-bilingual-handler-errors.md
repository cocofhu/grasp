# 2026-12-06（补齐分享页、公开审批、Embed 和 Live 的接口错误码）

- 日期：2026-12-06
- 范围：`server/internal/{apperr,chatsession,engine,handlers,models,prompts,services}`，`web/src/{components,lib,locales,views,data}`，`CHANGELOG.md`。
- 做了什么：为公开与登录接口的失败响应登记错误码，保留审批状态、接管冲突快照和旧客户端读取的机器值。Live 校验错误携带命名参数。公开回复失败时，服务端记录底层原因，访客只收到可翻译的提示。
- 为什么：浏览器过去会把机器值、英文诊断或 HTTP 状态当成提示。接管等操作还会依赖异常文本判断下一步，翻译消息会干扰这些判断。
- 如何验证：Go 测试覆盖公开错误脱敏、Live 参数和 HTTP 200 的已结束状态，并扫描 handler 的 Gin 错误响应。前端通过真实客户端入口分别验证中文、英文提示，通过语言目录测试核对错误码和命名参数。
