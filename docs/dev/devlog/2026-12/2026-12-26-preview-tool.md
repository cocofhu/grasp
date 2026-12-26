# 2026-12-26 应用预览插件注册并执行 set_preview

- 日期　2026-12-26
- 范围　#1835，`plugins/preview`、`plugins/agent-loop`、`plugins/mcp`、`plugins/desktop-browser`、`plugins/http/handlers`、`cmd/grasp` 及生成清单、测试与文档。
- 做了什么　Preview 声明 `set_preview`、提供中英文说明并检查会话令牌和授权。项目恢复后，工具和 HTTP 共用一个预览服务。端口通过探测和监听进程检查后才能替换登记，外部网址按原规则校验。登记提交后才通知桌面。删除 MCP Host 中的执行分支、内存登记和旧绑定。HTTP 路由、工具参数、错误和预设保持原样。
- 为什么　同一个沙箱里的会话各自选择应用入口。更新入口失败时应保留旧值，应用切换也应保留 `pin_artifact` 固定的产物版本。让预览服务独立管理登记和读取，可以让没有桌面或产物插件的产品继续使用应用预览。
- 如何验证　在仓库根目录运行 `go test ./plugins/http/handlers -run '^Test(PreviewAddressRoundTrip|SetPreviewReplacementPreservesPinnedArtifact)$' -count=1`。使用 SQLite、模拟 Runner 和本地 HTTP 应用，通过 MCP 固定产物、登记端口并改为外部 URL。两种入口均可打开，旧代理失效，错误参数、同沙箱另一会话和已固定的产物互不影响。`go test ./plugins/preview/... ./plugins/mcp/... -count=1` 覆盖授权、探测、事务回滚、地址策略和工具声明。
