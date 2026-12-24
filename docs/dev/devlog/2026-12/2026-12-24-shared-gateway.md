# 2026-12-24

- 日期为 2026-12-24。
- 范围涉及 `plugins/sandbox/gateway`、`sandbox-gateway/gateway`、配置示例及 Gateway CI。
- 单进程独占的恢复目录和内存中的停止票据会阻碍副本接管。本次提供内部控制 API，保留沙箱 Runtime 到 Server 的连接。每个资源池的副本共用 PostgreSQL、加密密钥和 Redis，通过按沙箱加锁、持久化操作意图和条件写入协调生命周期。
- 测试使用独立的 PostgreSQL schema 和 Redis，覆盖密文校验、跨实例创建和恢复、待处理快照、锁互斥、停止票据与过期写入。运行 Gateway 单测、覆盖率门禁、go vet 和 Server 的 Gateway 模块测试。
