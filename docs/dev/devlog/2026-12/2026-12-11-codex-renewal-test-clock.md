# 2026-12-11（Codex 登录续期测试对齐时钟）

- 日期：2026-12-11
- 范围：`server/internal/codexlogin/codexlogintest/fixtures.go`、`server/internal/codexlogin/internal/app/manager_test.go`。
- 做了什么：OAuth 令牌夹具新增可选的 `Now` 时钟。`TestCodexLoginManagerScheduledRenewalRefreshesOnceAndPushesAll` 让夹具与管理器使用同一个拨快 200 小时的时钟，并在并发调用结束后再调用一次 `EnsureFresh`，断言不会再次刷新。产品代码不变。
- 为什么：夹具按真实时间签发 240 小时有效的令牌，管理器却按拨快后的时钟判断，刷新后仍只剩 40 小时，低于 96 小时的续期阈值。第一次刷新完成后才到达的调用会再刷新一次，测试偶发 `refresh requests = 2, want 1`，在 #1719 等 PR 的 CI 中出现。
- 如何验证：修复后该用例在 `-race` 下运行 200 次和 100 次均通过。去掉夹具时钟、只保留新增断言时，5 次运行全部失败，可稳定复现原问题。`go vet` 覆盖引用夹具的包，`go test ./internal/codexlogin/...` 通过。
