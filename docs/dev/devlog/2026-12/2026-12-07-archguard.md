# 2026-12-07（服务端模块清单与架构守卫）

- 日期：2026-12-07
- 范围：`server/modules.json`、`server/internal/{archguard,models,chatcmd}`、`.golangci.yml`、`.github/CODEOWNERS`、`AGENTS.md`、`docs/content/guide/modules.md`
- 做了什么：登记服务端模块、层级、依赖和表归属。用 Go 类型信息检查模块边界，按原因登记存量。启用 `depguard` 和 `interfacebloat`，并将 `chatcmd` 已有常量改为引用 `models` 的同值常量。
- 为什么：确立模块搬迁前的边界和规模，让后续改动可以验证依赖方向、表归属和包大小。
- 如何验证：模块守卫及其正反例、对话上下文表征测试、模型依赖树、三个 Go 模块的 lint、服务端全套测试和文档构建。守卫耗时及各类白名单条数见 #1467 的 PR。
