# 2026-12-20（防止接管后迟到派发和跨实例回收项目）

- 日期为 2026-12-20。
- 范围包括 `server/internal/{conversationops/session,gateway,projects,sandbox,sandboxops,database/testdata/schema}` 及 `sandbox-gateway/sandbox/{internal/handler,internal/service,docs/PROTOCOL.md}`。
- 会话在 WebSocket 写入前再次核对队列归属。接管连接携带 `observeOp`，Runtime 在登记观察者前用入队锁核对该编号。若尚未入队，便拒绝后续迟到请求。已接收的操作仍能观察、取消和回放。
- 项目的 Git 操作与初始化可以共享使用权。回收和删除需要独占使用权。新增的 `sandboxes.workspace_leases` 记录持有者和到期时间，租约每 30 秒续期，90 秒未续期即失效。归档写入、释放及失败回写在短事务内核对持有者。三种数据库的结构快照已更新。按照本次项目版的部署约定使用新库，同步部署 Server 和 Runtime。
- 创建对账区分资源仍在创建和 Runtime 未连接。对后者查询实时状态，确认停机后接管暂停记录并释放配额。备份按目录剪枝，保留同名文件和 Git 元数据，以免合法分支的引用被误排除。
- 修复前，旧控制器可在取消成功后继续派发，也能在另一控制器使用工作区时完成停机。创建中断可能长期占用配额。单个仓库丢失分支引用会阻断整个项目的恢复。
- 验证覆盖两个控制器交错接管、独立数据库连接之间的租约竞争与过期、Runner 断线后对账，以及真实 Git 双仓工作树的 tar 备份和恢复。使用 SQLite、MySQL 和 PostgreSQL 验证结构快照与租约。服务端和 Runtime 的专项用例在 Go 竞态检测下各运行三次。
