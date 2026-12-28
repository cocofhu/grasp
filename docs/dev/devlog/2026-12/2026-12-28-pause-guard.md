# 2026-12-28（暂停前复核共享沙箱的待交付工作）

- 日期为 2026-12-28。范围包括 `plugins/agent-loop/execution/session`、`plugins/conversation/queue`、`plugins/sandbox/{gateway,manager/resident,records,locales}`、`sandbox-gateway/{link,sandbox}` 和中英文生命周期帮助。
- #1862 的独立审批对照在修改前连续两轮漏报。Worker 现在从队列到执行再到交付依次核对，独立读取审批等待表，保存续聊指针后才交还执行位。Server 还检查已退出队列、仍待人工核对的外部操作。
- Runner 通过原活动流区分终端和有效的桌面控制权。内部 SSH、桌面观察、WSS 保活都不占用交互名额。保留后台进程扫描与原生快照语义。Server 在归档比对和只读封存后重新核对。登记释放时，主动暂停与自动回收都要求活动时间没有变化。重试快照暂停时也要检查仍在运行的原实例，状态未知则保留释放意图。
- 复现时在 Linux 上设置专用 `TEST_POSTGRES_DSN` 和 `TEST_REDIS_URL`。运行下列命令。测试使用隔离 schema 和测试 S3。两个 Server 连接池分别观察回答插入前、提交前、ACK 后未释放三处，检查停止冲突、批量清理跳过、原轮次交付和最终释放。Gateway 联测使用真实 Runner 和本地 CLI 替身，丢弃首次 ACK 后切换 Gateway，再让独立的 Python 写入进程等待放行。分配、文件封存与云厂商停止使用替身。
- 普通用户在共享宿主机上可能无法读取其他用户的 `/proc/<pid>/cwd`。Gateway 联测在这种环境中由夹具只观察测试写入进程的真实工作目录。另用 `TestWorkspaceJobsLiveWriter` 将该子进程的真实 procfs 条目交给 Runner 的活动判定函数，验证原子改名、退出前后状态。在可读取完整进程表的隔离 root 环境中，Gateway 联测的写入检查也走真实 Runner。生产路径遇到读取失败仍报告状态未知，禁止释放。

```bash
go test -C sandbox-gateway/sandbox -race -count=3 -run 'Test(RuntimeActivity|TurnDeliveryFence|Activity|TerminalActivity|WorkspaceJobs|RunnerMCP)' ./internal/service ./internal/daemon ./internal/projectchat
go test -count=1 -run 'Test(FinalDeliveryPostgres|ActionReviewPostgres|Pause|SnapshotRetryRechecks|BackgroundOnly|ExternalSession)' ./plugins/agent-loop/execution/session ./plugins/conversation/queue ./plugins/sandbox/manager/resident
go test -C sandbox-gateway/gateway -count=1 -v -run '^TestTurnDeliveryHandoff$' ./internal/service
```
