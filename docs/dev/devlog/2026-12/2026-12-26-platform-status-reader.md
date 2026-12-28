# 2026-12-26 平台状态查询独立装配

- 日期：2026-12-26
- 范围：`plugins/conversation/`、`plugins/http/`、`cmd/grasp/`
- 做了什么：会话插件单独提供 `platformstatus/api.Reader`，生成的路由装配将它直接交给已登录的 `GET /api/stats/platform-status`。查询复用活跃会话计数和账本的汇总、核算读取。状态与报表共享时区解析和本地日边界，移除了原来的 `reporting.Dashboard` 和 HTTP 转接字段。
- 为什么：状态查询只需要活跃数、累计和当日用量及核算状态。报表缺失或查询失败时，登录用户仍应能读取这些数据。
- 如何验证：在仓库根目录运行 `go test ./plugins/conversation/platformstatus/... ./plugins/conversation/reporting/... ./plugins/http/handlers ./cmd/grasp -run 'TestPlatformStatus|TestTokenAccounting|TestActiveCountUsesOneStatement|TestReportingReadHTTPContract|TestCompiledRuntimeBindings' -count=1`。SQLite 上分别注入空报表和会报错的报表，报表返回 500，两组状态请求均为匿名 401、普通用户 200，响应字段及核算结果正确。原有契约快照、跨日统计和生成装配测试通过。
