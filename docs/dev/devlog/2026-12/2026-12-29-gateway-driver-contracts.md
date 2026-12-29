# 2026-12-29（补充 Gateway 驱动接口测试）

- **日期**　2026-12-29
- **范围**　`sandbox-gateway/gateway/internal/driver/driver_test.go`
- **做了什么**　直接测试恢复时对未完成创建请求的筛选、拒绝与结果未知时的错误分类、清理进度、资源池目标和源码目录。验证筛选结果不会修改原记录，底层错误保持可识别且不会进入公开的拒绝信息。
- **为什么**　Gateway 在连续两次 CI 中的覆盖率为 90.0% 和 89.9%。共享驱动包缺少直接单测，调用方的测试也没有计入该包的覆盖率。
- **如何验证**　在 `sandbox-gateway/gateway` 运行 `go test -race -cover ./internal/driver`。在 `sandbox-gateway` 配置独立的 PostgreSQL 16 和 Redis 7 测试服务，使用原脚本 `./scripts/cover-check.sh gateway 90` 验证整个模块。
