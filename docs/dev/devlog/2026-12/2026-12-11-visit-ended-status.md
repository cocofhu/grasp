# 2026-12-11 统一访问结束错误的状态

- **日期** 2026-12-11
- **范围** `server/internal/apperr`、`server/internal/visitmodel`、`server/internal/engine`。
- **做了什么** Visit 模型更新与共享评审统一使用 `visit_ended` 错误构造，状态为 409，并保留各入口的文案。
- **为什么** 共享评审异步处理旧迭代时曾构造 400，同一错误码对应了两个状态。
- **如何验证** 核对浏览器与 Embed 的模型更新 HTTP 契约，并测试共享评审错误构造。
