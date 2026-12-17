# 2026-12-11（固定默认工作流与预览抽屉基线）

- 日期：2026-12-11
- 范围：`server/internal/engine`、`server/internal/handlers`
- 做了什么：用已嵌入的默认流程图和四个 Agent 的能力声明运行旧引擎，覆盖首条消息触发提问、确认后首次进入实现、评审失败回退、复验通过后交付并汇总五份产物，以及三次回退耗尽后失败。预览抽屉测试固定登录签发、一次性换票、通过 `/public/approvals` 读取对话及产物的 HTTP 响应。
- 为什么：#1700 更换执行路径和拆分抽屉授权时，需要用现有产品默认配置回归这些行为。新用例复用引擎测试执行器及 HTTP 快照夹具，可独立于 Docker 运行。
- 如何验证：`go test ./internal/engine ./internal/handlers -count=1 -run '^(TestDefaultWorkflowReviewAndDelivery|TestEmbedSessionFlow|TestAppShareAndSoloEmbedHTTPContracts)$'`。
