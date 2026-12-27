# 2026-12-27（项目沙箱冷恢复时核实实例和工作区写入权）

- 日期：2026-12-27
- 范围：`sandbox-gateway/{gateway,link,sandbox}`、`plugins/sandbox/{gateway,manager}`、`plugins/projects/workspaces`
- 做了什么：文件冷恢复和 E2B 换机时更新实例凭据与启动身份。注册和开流核实提供方资源，项目恢复期间只允许当前写入者通过 SSH 具名流校验工作区。Gateway 仅保存临时写入权的摘要，连接持有者在转发恢复数据前复核写入权与连接归属。已开会话接收新命令前重读当前实例，核对启动代次、工作区和设备，再检查该连接的归属。Kubernetes 在这一步按沙箱标签查询 Pod。按持久化记录核对共享根目录、独立副本的创建凭据及 Git Worktree 关联。清单先按持久化的实例绑定匹配 Redis 路由，匹配成功后再限并发核验设备。同一份清单复用命名空间和 Pod 列表，返回在线状态前复核实例版本和连接归属。文件恢复按轮次分开暂存，解压完成后才允许发布。在工作区目录锁内核对回执和轮次，用 Linux 的 `RENAME_NOREPLACE` 逐项移入，保留挂载根目录和后续编辑。
- 为什么：原沙箱 ID 可沿用，旧连接和快照内存可能携带上次的启动凭据。保留同一实例的重连和项目协作需要分别检查实例、启动与写入权。两次恢复同一快照时，迟到的完成通知可能把后一轮的残缺文件标为已安装。
- 如何验证：在隔离 PostgreSQL、Redis 与测试 S3 中运行 `TestColdRestoreWorkspaceModes`、`TestRunnerColdStartAcrossReplicas`、`TestProjectColdStartRequiresWriterConfirmation` 和提供方测试。检查恢复后的三处标记与原件、过期写入和注册、同实例重连、设备状态未知时的拒绝。用纯 Go 测试 `TestRunnerAdmissionLifecycle`、`TestRunnerAdmissionRechecksLaunch` 和 `TestRunnerCommandChecksOnlyItsAllocation` 检查暂停、恢复交接、同代重连、单一写入者和查询范围。`TestRunnerInventory` 和 `TestRunnerInventoryScope` 检查无路由时零次设备读取、12 条记录分别有 0、2、12 条登记时的 5 秒预算（每次设备核验 450 毫秒）、恢复写入权、路由撤销和跨请求重新读取。用 `TestRestoreTransaction*` 在本机临时目录延迟交付准备和发布脚本，截断第二次解压，检查重试、取消、清理竞争、回执写入失败时的回滚和发布中断后的重试。`TestWorkspaceRetiresOpenWriter` 覆盖三副本交接和确认后的旧流。`TestWorkspaceWriterIsPrivateUntilChecked` 和 `TestPrivateSSHRetirement` 核对实际开流身份以及换代和取消后的回收。提供方使用本地测试替身，真实集群和云端虚机需另行验证。
