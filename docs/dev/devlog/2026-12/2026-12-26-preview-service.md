# 2026-12-26 应用预览插件管理端口登记和反馈

- 日期　2026-12-26
- 范围　#1834，`plugins/preview`、`plugins/agent-loop`、`plugins/http`、`cmd/grasp`、产品清单及相关测试和文档。
- 做了什么　将两种地址策略、路径校验、端口登记和反馈服务整体移入 Preview。新库的 `session_preview_ports` 和 `preview_issues` 都由 Preview 声明。HTTP 通过 `preview.issues` 取得反馈服务。项目恢复后，宿主将同一个预览服务接入 MCP 和 HTTP，停止项目时只解除本地绑定。四个标准产品与 Core 测试组合都包含 Preview。
- 为什么　共享沙箱里的会话需要独立登记应用并保留各自的反馈。Agent Loop 在项目打开后提供实时的会话分配查询，预览的数据和地址策略由同一个插件维护。产品标识随插件清单更新，按新产品初始化空库。
- 如何验证　`TestPreviewTableRegistration` 核对产品和仓库测试清单中两种模型各出现一次。SQLite、MySQL 8.4、PostgreSQL 16 的新库初始化、重开及结构快照比对通过。运行 `go test ./cmd/grasp -run '^TestPreviewRestartAndIsolation$' -count=1`，在 SQLite 上通过 MCP 登记端口和带转义路径的入口、通过登录态 HTTP 提交反馈，释放数据库连接和插件后重新启动。同一沙箱的第二个会话能登记自己的应用，无法覆盖原登记、读取或删除原反馈。`TestPreviewAddressRoundTrip` 验证路径代理和独立域名保留原始请求 URI。测试使用模拟 Runner 和本地 HTTP 应用。
