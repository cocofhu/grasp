# 2026-12-08（Solo 队列恢复与回放）

- 日期：2026-12-08
- 范围：`server/internal/soloflow`、`server/internal/services`、`server/internal/acpchunk`、`server/internal/run/api`、`server/internal/handlers`、`server/internal/router`、`server/modules.json`、`server/openapi.yaml`、`web/src/lib/api/generated`
- 做了什么：Solo 编排接管 worker 登记、待恢复队列和订阅。沿用原锁、FIFO 和存储顺序。记录端保留查询与事务，引用和历史负责展示，TaskInfo 在原只读事务里读取用量及关联 Run。登记普通与 Embed 的 WebSocket 握手。
- 为什么：落实 #1472 阶段 2 和 #1473，删除 Solo 记录模块对命令、历史和报告编排的依赖。
- 如何验证：冻结旧路由握手状态、响应头、回放和取消权限。重放原表征，执行服务端、三库快照、严格 OpenAPI 兼容、生成类型和 Web 门禁。真实 Agent 与重启重连由 PR 工作流验证。
