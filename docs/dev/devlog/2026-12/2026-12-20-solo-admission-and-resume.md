# 2026-12-20（Solo 沙箱预留和会话绑定一起提交，保护已恢复的工作区）

- 日期为 2026-12-20。
- 范围包括 `server/internal/solo`、`server/internal/soloflow` 和 `server/internal/sandboxops/resident`。
- [PR #1788](https://github.com/cocofhu/grasp/pull/1788) 的补充测试发现，工作流会话重启期间如果再次关闭或绑定写入失败，网关仍可能启动一个未绑定的沙箱。服务在重启登记后、申请沙箱前退出，也会留下没有启动回调的会话。
- 新沙箱预留和会话绑定共用已有的容量事务。绑定失败会回滚预留，提交成功后才启动沙箱。复用工作流沙箱时核对会话、所有者、运行记录和重启次数。启动检查将未绑定且没有可复用预留的中断重启标记为可重试的失败。
- 删除或重启已停止的会话时，先以读取到的会话版本写入关闭状态，再写沙箱清理标记。恢复操作以同一版本申请启动。恢复先成功时，过期请求在触发清理前返回冲突。释放先成功后若发生中断，后台可以根据关闭记录继续清理。
- 用 SQLite 和模拟网关重放并发恢复、工作流关闭、绑定写入失败和重启中断，核对保留的沙箱、回滚后的容量和重试结果。回归测试在 `server` 下运行 `go test -race -count=3 ./internal/soloflow/session -run 'TestSolo(ResumeWins|InterruptedRestart|Delete|Restart|Sweep)|TestWorkflowRestartRequiresBinding'`。
