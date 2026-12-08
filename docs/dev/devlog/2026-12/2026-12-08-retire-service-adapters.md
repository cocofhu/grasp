# 2026-12-08 移除已落地领域的旧服务接线

- 日期：2026-12-08
- 范围：`server/cmd/server`、`server/internal/{artifact,audit,engine,handlers,notification,services,workspace}`、`server/modules.json`
- 审计生产者直接提交 Audit 的记录契约，保留原归属推断与脱敏。Audit 持有列表和分面共享的时间窗口。通知、设置和产物调用现有模块接口，通知测试随其实现归档。
- 旧包装器只转发调用。移除它们后，组合根可直接接入现有模块，配置应用顺序、产物交付回调及存储归属保持一致。
- 核对原审核窗口、通知分页与标记、工作区设置、产物文件和旧 HTTP 响应。全量服务端、数据库模式与注册顺序、架构守卫及正式 Agent 和重启检查提供合并验收。
