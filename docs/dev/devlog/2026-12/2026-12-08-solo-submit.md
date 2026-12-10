# 2026-12-08（Solo 提交和单轮执行）

- 日期：2026-12-08
- 范围：`server/internal/soloflow`、`server/internal/services`、`server/internal/handlers`、`server/internal/router`、`server/modules.json`、`server/openapi.yaml`、`web/src/lib/api`
- 做了什么：由 Solo 编排负责提交校验和单轮执行。普通页面和嵌入抽屉继续使用各自的鉴权入口和同一个 FIFO worker。保留住留锁、记录写入顺序、请求错误、停止后的部分回复及两路提交的 JSON。
- 为什么：落实 #1472 阶段 2 和 #1473 的提交契约，从 Solo 记录服务移出执行顺序并登记已有的两条 HTTP 操作。
- 如何验证：先冻结 15 份旧 Gin HTTP 响应，迁移后重放并验证等待顺序、steer 和取消。运行服务端、三库模式快照、根、文档和 Web 检查。真实 Agent 和重启重连由 PR 工作流验证。
