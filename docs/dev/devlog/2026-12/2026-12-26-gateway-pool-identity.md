# 2026-12-26（Server 副本变化时沿用原资源池）

- 日期：2026-12-26
- 范围：`sandbox-gateway/gateway/internal/{service,store}`、`sandbox-gateway/RUNNER.md`、中英文 Runner 帮助和 `CHANGELOG.md`。
- 做了什么：用池签名密钥对池 ID、驱动及资源目标计算摘要，继续核对凭据指纹、沙箱流量目标和 Kubernetes 命名空间 UID。重启只读已有登记，首次登记并发时由 PostgreSQL 主键决定写入方。逐条验证保存的 Runtime 地址格式、池、实例、签名和命名空间。只支持全新安装。
- 为什么：Server 扩缩、重排或换址会同时触发空池摘要冲突和已有实例校验失败。运行中的沙箱仍依赖分配时的接入参数，重启时必须保留恢复记录。
- 如何验证：使用隔离的 PostgreSQL 16、Redis 7 和模拟驱动，在 `sandbox-gateway/gateway` 运行 `go test -count=1 -run '^(TestPool.*|TestRunnerPoolLifecycle|TestRejectMismatchedProviderAccount)$' ./internal/service ./internal/store ./internal/driver/e2b`。旧实现复现两处拒绝。修正后空池和已有实例均接受副本变更，错误身份仍被拒绝，逐次比对登记密文、版本及沙箱整行均未改变。停机后冷重建使用新地址和新绑定。未连接真实云服务。
