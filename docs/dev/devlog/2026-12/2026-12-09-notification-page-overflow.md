# 2026-12-09 通知分页的极大参数不再溢出

- 日期：2026-12-09
- 范围：`server/internal/notification/service.go`、`server/internal/notification/notificationtest/contract.go`。
- 做了什么：通知列表的起止位置改为先比较页码与条数，再做乘法和加法，与内存 fake 的算法一致。页码或每页条数为 `math.MaxInt` 时返回空页或整页，回显原页码与每页条数，计数不变。
- 为什么：`(page - 1) * pageSize` 与 `start + pageSize` 在极大正整数下溢出，服务端 panic（`makeslice: cap out of range`）。 [#1556](https://github.com/cocofhu/grasp/issues/1556)
- 如何验证：共享契约新增两条 `math.MaxInt` 用例，修复前 SQLite 实现复现 panic，修复后 SQLite 与内存 fake 均通过。通知包、handlers 中的通知用例、`go vet` 与 `golangci-lint` 通过。
