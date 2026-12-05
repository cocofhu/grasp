# 2026-12-06 Solo 诊断采集与导出修正

- 日期：2026-12-06
- 范围：`server/cmd/server`、`server/internal/{logging,models,services,solodiag,handlers,apperr,prompts}`、`sandbox-gateway/{gateway,sandbox}`、`web/src/{data,locales}`
- 做了什么：`setup-code` 把日志写入标准错误。常规消息和历史查询跳过诊断列。诊断脱敏保留 token 用量，绑定的凭据过短时只导出可验证的诊断字段。收尾中的回合可以从同一截止点导出正文。历史日志和 MCP 审计独立读取，摘要使用会话语言。
- 为什么：部署工具从标准输出读取安装码。高频诊断事件需要与状态更新共存，因此补上会话和事件 ID 的联合索引，拆出日志归属查询，并让 PostgreSQL 的批量写入只锁住会话主键。Gateway 按沙箱异步保存有序事件，查询期间发生新的生命周期操作时，清单标明实例 ID 缺失。暂停时限时保存较短的容器日志尾部，重叠的带时间戳记录只保存一次，销毁时再写完整的日志查看器快照。
- 如何验证：用独立进程测试两种日志格式的安装码输出，在 SQLite 和 PostgreSQL 验证旧容器日志缺失时仍可导出 MCP 审计，在 PostgreSQL 验证并发状态更新和删除。回归覆盖收尾正文及脱敏、消息列表、重复日志、慢实例查询与销毁并发，以及 E2B 暂停和独立快照恢复后的身份。
