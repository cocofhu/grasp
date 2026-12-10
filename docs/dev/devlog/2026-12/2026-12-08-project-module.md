# 2026-12-08（迁移 Project 仓库目录）

- 日期：2026-12-08
- 范围：`server/internal/project`、`server/internal/repository`、`server/internal/codehosting`、仓库调用方、服务端注册、守卫清单和 OpenAPI。
- 做了什么：将 Project 的数据读写、校验和仓库快照投影归入模块。Workflow 与 Engine 注入仓库读口，Runtime 和 Sandbox 共用当前 Git 作者和凭据查询，Solo 接管活动会话读取。为五个已经实现的 Project 操作补齐 OpenAPI。
- 为什么：让 Project 持有自己的数据行，让调用方通过接口完成原有查询。保留已有仓库的数据形状、凭据范围、冻结选择和删除事务。
- 如何验证：重放 27 个真实 Gin 响应、事务回滚、Solo 活动计数、Run 仓库快照和三库模式快照。运行服务端、Web、根门禁、文档和契约检查。
