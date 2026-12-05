# 2026-12-06（合并双语错误响应与包装错误的渲染约定）

- 日期：2026-12-06
- 范围：`server/internal/apperr/error.go`、`server/internal/prompts/api_error_test.go`、`docs/dev/agent-i18n.md`。
- 做了什么：API 发出英文诊断，同时按请求语言渲染参数中的包装错误。包装增加的上下文随具体原因返回，独立的带码错误保留结构化参数。
- 为什么：两项修改分别改变了诊断语言和包装错误的处理。合并时需要同时保留这两种行为，避免中文请求丢失上下文或收到英文详情。
- 如何验证：`TestAPIError` 在两种请求语言下同时检查诊断、包装上下文和嵌套参数。`TestSaveRunArtifactHTTP` 和 `TestOnboarding` 系列分别覆盖产物保存接口和 Solo 重跑引导。
