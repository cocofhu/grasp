# 2026-12-26 SSH 接入按连接持有外部会话租约

- 日期　2026-12-26
- 范围　#1838，`cmd/grasp/ssh_gateway.go`、`plugins/sandbox/ssh`、`plugins/sandbox/api/sshaccess`、`plugins/sandbox/manager/resident` 和 `plugins/sandbox/architecture.json`。
- 做了什么　启动入口只接收公钥校验、撤销通知和外部会话接口。沙箱按账号和目标核对归属，在恢复锁内唤醒、连接并取得租约。SSH 入口只能打开通道、等待远端结束和释放租约。释放时先关闭转发，再停止续期并清理共享租约与本地计数。
- 为什么　连接和租约需要一起结束。保留原有通道限制、续期节奏和读写截止时间，避免把完整的沙箱服务或上游 SSH 客户端交给接入层。
- 如何验证　在仓库根目录运行 `go test -count=1 -cover ./plugins/sandbox/ssh` 和 `go test -count=1 ./plugins/sandbox/manager/resident ./cmd/grasp ./plugins/sandbox/gateway -run 'Test(SSH|DialSSH|StartSSHGateway|ProjectSSHAudit|ExternalSession|ConnectionRequiresProjectBinding|LateIDECleanup|ProjectTakeoverCancelsLostHeartbeat)'`。用虚拟时钟、内存租约和管道验证续期、续期超时与阻塞时的独立到期。用本地 SSH 替身和 SQLite 验证未授权拒绝、撤权、远端退出和释放。未连接外部 SSH 服务或真实 Runner。
