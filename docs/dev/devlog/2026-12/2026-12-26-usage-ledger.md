# 2026-12-26 Usage 接管用量账本和报告重放

- 日期：2026-12-26
- 范围：`plugins/usage/`、`plugins/identity/`、Sandbox 和 Agent Loop 上报入口、用量读取方、`profiles/`、`cmd/gen-plugins/`、服务装配与表清单。
- 做了什么：将 `tokenledger` 模块及 `token_usage_events`、`token_usage_reports` 两张表交给 Usage。它从 Storage 取得数据库和安装专用的用量桶，启动时重放 `usage/reports/`，向实时执行和恢复流程提供同一个 `usageinput.Reporter`，关闭时停止重试。Identity 移除账本构造、表注册和关闭动作。认证、Token 统计与定价路由保持原归属。
- 为什么：重复执行同一操作的恢复流程时，已完成的用量只能结算一次。所有产品均需要上报和读取用量，因此将 Usage 加入必需清单。新的插件集合产生新的安装标识，删除四种旧产品已无法命中的标识映射，按全新安装验证。
- 如何验证：在仓库根目录执行 `go test ./cmd/grasp -run '^TestCompiledUsageReplay$' -count=1 -v`。生成的服务在空 SQLite 库和本地 S3 测试服务上启动。报告写入后、插入收据前退出子进程，留下 1 个对象、0 张收据和 0 条事件。重启补记后再次投递相同对象，第二次重启仍为 1 张收据、同一条事件和 31 个 token，日志桶无待处理报告。SQLite、MySQL 8.4 和 PostgreSQL 16 的全新库快照均与原文件一致。四种标准产品、仅含 Core 的产品、逐项缺失必需插件和选装组合测试通过。
