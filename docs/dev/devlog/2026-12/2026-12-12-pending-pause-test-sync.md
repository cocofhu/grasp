# 2026-12-12 等待沙箱首次暂停请求完成再模拟重试

- 日期：2026-12-12
- 范围：`server/internal/sandboxops/resident/sandbox_standard_snapshot_test.go`
- 做了什么：`TestConfirmedPendingPauseKeepsSoloSaving` 在观察到释放意图后获取并释放同一沙箱的恢复锁，等首次暂停请求处理完返回值，再检查状态并切换模拟网关的 `PausePending`。保留所有断言，生产代码不变。
- 为什么：[PR #1705 的竞态检查](https://github.com/cocofhu/grasp/actions/runs/48973364018/job/150635415620) 检测到测试和模拟网关并发读写 `PausePending`。回收流程在调用网关之前就写入 `releasing`，此时首次请求仍可能在途。未修改的 `main`（`19fa8fe3f`）在 40 轮中复现了 1 次相同竞态。
- 如何验证：在 `server/` 执行 `go test -race -count=100 ./internal/sandboxops/resident -run '^TestConfirmedPendingPauseKeepsSoloSaving$'`，分别在仅应用这项修复的主线、PR 分支及七项改动的组合版本通过。PR 分支的 `go test -race -count=1 ./internal/sandboxops/resident` 和 `go vet ./internal/sandboxops/resident` 也通过。
