# 2026-12-20（防止 Solo 会话重启后被旧请求删除，补偿关闭中断后的清理）

- 日期为 2026-12-20。
- 范围包括 `server/internal/solo/internal/store`、`server/internal/soloflow` 和 `server/internal/sandboxops`。
- [#1787](https://github.com/cocofhu/grasp/issues/1787) 中，旧沙箱销毁后，重启可能抢先绑定新沙箱。另一个中断点在会话关闭已提交、沙箱清理标记还未写入时。
- 删除事务先锁定并核对会话 ID、所有者、状态、沙箱 ID 和重启次数，再清理消息和工作区。事务提交后才释放内存中的会话。重启在申请新沙箱前核对同一组字段，过期的请求返回 HTTP 409。
- 后台扫描批量查询已关闭会话的绑定。只有会话 ID 和沙箱 ID 双向匹配时才补写清理标记，随后走原有的取消与重试流程。查不到会话、读取失败或绑定不符都不会触发这项清理。
- 在 SQLite 与模拟 E2B 网关上复现删除和重启的两种交错顺序，注入清理标记写入失败和网关删除失败，核对重试后保留会话记录、释放已关闭的沙箱。另验证休眠快照及绑定不符的记录保留。回归测试可在 `server` 下执行 `go test -count=1 ./internal/soloflow/session -run 'TestSolo(Delete|Restart|Sweep)'`。
