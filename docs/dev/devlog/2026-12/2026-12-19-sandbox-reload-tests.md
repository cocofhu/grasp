# 2026-12-19（沙箱配置重载回归测试）

- 日期为 2026-12-19。范围是 `server/internal/config/sandbox_reload_test.go`。
- 补测环境变量覆盖配置文件、错误重载保留原配置，以及监听器停止和重新启动时的行为。使用模拟文件事件和测试时钟，避免依赖真实的文件系统通知时序。
- 在 #1783 中，平台模块的覆盖率低于既有门槛。新增用例验证沙箱运行时路径、创建超时和私有端点的实际配置值，保留原有门槛。
- 用 `go test -race -count=10 ./internal/config -run '^TestSandbox(RuntimeConfigReload|WatcherRestartCancelsPendingReload)$'` 验证。
