# 项目设置支持归档、按需恢复和输入完整名称后永久删除。操作中断后可从归档列表继续。

2026-12-28 · #2018

- Scope — projects, conversation, sandbox management, previews
- Change — 项目设置支持归档、按需恢复和输入完整名称后永久删除。操作中断后可从归档列表继续。
- Reason — Keep the project write barrier and cleanup receipt across controller changes. Require an owner-scoped review and reject unavailable inventories or other accounts’ sessions.
- Verification — Lifecycle tests with two service instances against MySQL and PostgreSQL, project admission, desktop reconnect, desktop and mobile confirmation paths.
- Review — 设置写入屏障后再次核对沙箱、服务和工作区状态。清理开始前如有变化，恢复原有项目状态并要求重新确认。
- Diagnostics — 仅内部诊断入口可用新生成的临时标识创建沙箱，仍执行配额、资源池和握手检查。项目入口继续校验归档与删除状态。
