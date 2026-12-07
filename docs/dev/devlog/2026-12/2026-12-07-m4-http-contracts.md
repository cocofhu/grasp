# 2026-12-07 固定 services 拆分前的 HTTP 契约

- 2026-12-07，在 `server/internal/handlers` 及其 `testdata` 增加 Solo、Sandbox、Run 和 Workflow 的 45 个 HTTP 表征响应。
- 通过现有路由、会话 Cookie、隔离数据库与假 Gateway 固定列表、详情、状态操作和错误的响应。夹具包含分页、归档日志及已发布的 Workflow 版本。Workflow 恢复时间和 Run 的复审会话代数先核对数据库或进程状态，再归一化。
- 为 #1472 搬迁准备可重复比较的基线，现有 Ledger、Workspace Changes、Share、Identity、Artifact 和 `/v1` 表征继续原测试。
- 在原发布实现 `4b01de3d7` 捕获并重复比对四组金样。
