# 2026-12-12（假网关的待完成暂停开关加锁）

- 日期：2026-12-12
- 范围：`server/internal/sandboxgw/sandboxtest/fakegw.go`、`server/internal/sandboxops/resident/sandbox_standard_snapshot_test.go`、`server/internal/sandboxops/resident/solo_paused_test.go`。
- 做了什么：假网关在锁内读取 `PausePending`，新增 `SetPausePending`。两个在请求发出后切换该开关的测试改用这个方法。产品代码和测试断言不变。
- 为什么：`TestConfirmedPendingPauseKeepsSoloSaving` 在 `-race` 下偶发数据竞争。测试写开关时，网关的 HTTP 处理协程可能刚读过它。经 HTTP 和数据库建立的先后关系不在竞争检测器的观察范围内，所以无锁的读写会被判为竞争。`TestSoloWake` 中切换同一开关的写法相同。
- 如何验证：`TestConfirmedPendingPauseKeepsSoloSaving` 在 `-race` 下运行 200 次，`TestSoloWake` 运行 50 次，均通过；`resident` 与 `sandboxgw` 各包的 `-race` 测试通过。
