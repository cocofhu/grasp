# 2026-12-07（Agent 后端代码适配器）

- 日期：2026-12-07
- 范围：`server/internal/runtime`、`server/modules.json`、模块指南。
- 做了什么：将八个现有 ACP 构造入口登记成 Agent 后端扩展点，保留原实例、Profile 选择、会话与共享工作区装配。描述及生成清单沿用 #1496 的来源。
- 为什么：为现有后端固定代码登记和契约测试边界。
- 如何验证：检查八家构造契约、生产 Profile 分派、原 runtime 和生成校验、三库模式与 Agent CI。
