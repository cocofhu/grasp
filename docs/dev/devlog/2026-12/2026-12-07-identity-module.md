# 2026-12-07（Identity 模块）

- 日期：2026-12-07
- 范围：server/internal/identity、首次启库和表注册、SSH 与工作流所有者接线、HTTP 入口、OpenAPI 和 Web 生成类型。
- 做了什么：将安装、账号、会话和两类密钥的五张表与实现归入 Identity。HTTP 与远程入口调用模块契约，Workflow 所有者提供按 ID 的既有读取，平台提供原 SSH 公钥解析。
- 为什么：按 #1471 第 4 步落实 Identity 的数据归属，按 #1473 补齐对应的 16 个 HTTP 操作。
- 如何验证：在原入口记录 40 份 HTTP 金样，对照三库模式、注册与种子顺序、原会话和键撤销、SQLite 与内存共享契约、路由守卫、oasdiff 和前端生成与类型检查。
