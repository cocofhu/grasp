# 2026-12-06（按请求语言渲染 API 错误的嵌套参数）

- 日期：2026-12-06
- 范围：`server/internal/apperr`、`server/internal/handlers`、`server/internal/engine/run_artifact.go`、`server/internal/prompts/api_error_test.go`、`CHANGELOG.md`。
- 做了什么：HTTP 响应和 WebSocket 拒绝帧使用英文诊断，按请求语言递归渲染可本地化的参数。保存产物失败时，从校验错误取英文诊断，同时保留可翻译的具体原因。
- 为什么：中文请求保存空白文本产物时，浏览器收到的 `params.detail` 已固定成英文，而英文请求收到的 `message` 却是中文。
- 如何验证：通过实际产物保存接口分别发送中文和英文请求，断言 HTTP 状态、错误码、英文诊断和本地化详情。另用图校验错误检查 HTTP 和 WebSocket 输出，用多层错误参数检查递归渲染。
