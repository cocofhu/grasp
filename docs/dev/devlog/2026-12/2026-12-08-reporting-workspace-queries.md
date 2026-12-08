# 2026-12-08（Reporting 与工作区查询归属）

- 日期：2026-12-08
- 范围：`server/internal/reporting`、Run 和 Solo 活跃数量、工作区查询、组合根及 HTTP。
- 做了什么：Reporting 接管 Token 汇总、明细、定价及平台状态。组合根直接装配 Workspace 和 Workflow 原读取入口。Solo 校验所有者后沿用同一个只读事务，计算任务用量并读取关联 Run。
- 为什么：落实 #1472 阶段 4，消除旧服务包中 Reporting 的实现和两条跨表例外。
- 如何验证：价格和 Token ledger 原 HTTP 快照、原统计和 Solo 用量测试、守卫、三数据库模式快照和注册顺序。
