# 2026-12-26（按已授权的池选择 Gateway 控制客户端）

- 日期：2026-12-26
- 范围：`plugins/sandbox/{settings,gateway,manager/resident}`、`cmd/grasp/config`、`sandbox-gateway/gateway/cmd/server`、本地构建与测试入口、部署示例和配置文档。
- 做了什么：Server 按池校验控制地址、独立密钥和可选私有 CA。项目服务可将已授权的池传给创建任务。查询和恢复从保存的 ID 解析池。拒绝旧全局地址，不转发重定向或回显错误响应体。保持 Runtime 认证及数据通道不变。
- 为什么：同一 Server 中不同池可能分配相同的原生 ID。仅修改默认池无法表达同一进程的交错创建。现有 Docker 测试使用真实 Gateway，原校验拒绝全部 HTTP 监听。为单机 Docker 开放回环 IP 和对应的就绪探测，继续拒绝共享监听及 Redis，保留原注册处理与 `runPool`。
- 如何验证：`go test -count=1 ./plugins/sandbox/manager/resident -run '^TestAuthorizedProjectPools$'` 通过。两个独立 TLS 记录服务核对 Kubernetes 与 E2B 的身份、创建、查询和恢复。切换默认池后保留原绑定，交换 CA 后两边都拒绝连接。配置、错误脱敏、离线池与 Runtime 回归通过。隔离 PostgreSQL 16 上的 `TestManagerLaunchContract` 三种时序均通过。未使用真实云服务或部署环境。
