# 2026-12-07（代码托管扩展点）

- 日期：2026-12-07
- 范围：`server/internal/codehosting`、凭据与沙箱目录装配、Solo 引用与交付角色包、模块手册。
- 做了什么：显式登记 GitHub 和 GitLab，复用原仓库作用域校验。Issue、PR 和 Discussion 引用共享原 REST/GraphQL 客户端及缓存。交付角色从两家提供者读取原中英文指引，仍由原 Agent 调用相同的 CLI。
- 为什么：让仓库认证、GitHub 引用读取和 Agent 交付各自通过已登记的代码托管契约接入。
- 如何验证：运行两家提供者和生产登记的共享契约、原 GitHub 与凭据用例、Git 认证脚本、完整角色包字节与覆盖表征、Go 和三库模式门禁。
