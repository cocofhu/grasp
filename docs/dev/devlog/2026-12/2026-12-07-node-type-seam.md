# 2026-12-07（节点类型扩展点）

- 日期：2026-12-07
- 范围：`server/internal/nodereg`、`server/internal/nodetype`、`server/internal/engine` 和模块指南。
- 做了什么：让六类节点分别提供规格和执行逻辑。引擎、图校验与前端清单读取同一份有序登记，变量、产物、门禁和 Agent 仍在原上下文运行。
- 为什么：在一个提供者内定位节点的定义、控制流和契约测试。
- 如何验证：比较原前端清单和五种引擎结果的完整 JSON，运行六类共享契约、原 SQLite 执行与恢复、archguard、Go 和三库模式门禁。
