# 2026-12-09（插件认领核心路由，引用搜索路由由插件处理）

- 日期：2026-12-09
- 范围：`server/internal/plugin/`、`server/internal/router/`、`server/internal/handlers/`、`server/internal/soloflow/session/`、`server/internal/plugintest/`、`server/cmd/server/main.go`、`plugins/reference/server/`、`docs/dev/feature-plugins.md`
- 做了什么：
  - #1656。`plugin.Host` 新增 `Handle`：插件登记标准库 `http.Handler`，或认领核心已注册的路由，或在 `/api/plugins/<名称>/` 下新增路由。路由器在原注册位置挂载被认领的路由，保留路径、中间件和顺序；新路由挂在 `/api` 分组末尾；其他路径启动失败。
  - 新增 `plugin.Claim[T]`、`WithClaim`、`ClaimFrom`：核心处理器完成鉴权和范围解析后把结果和错误输出方式放进请求上下文，插件处理器读取。没有放进 `refapi`，因为该包已到导出名称上限 40。
  - 7 条 `references/search` 路由的查询解析、搜索和 JSON 输出移到插件的 `http.go`。核心的 5 个搜索处理器改为只做范围解析的 `SoloReferenceScope`、`LaunchReferenceScope`、`WorkflowReferenceScope`、`RunNodeReferenceScope`、`PublicAppPreviewReferenceScope`。Solo 服务新增 `SessionReferenceScope` 与 `LaunchReferenceScope`，handlers 的 Solo 端口不再包含搜索方法。
  - `/mcp/runs/:runId/references/:refId` 属于 `artifact` 模块（`read_reference` 的文件下载），留在核心。
  - 测试装配：handlers 测试夹具用 `plugintest.Host` 装配路由，`plugintest.UseReferences` 返回插件宿主供夹具重建路由；路由契约测试装配所选插件，并要求只由插件实现的模块在未选中插件时没有路由。`app_preview_share_test` 中预览分享的 Solo 搜索在最小构建下期望 404（默认构建仍为 400）。
- 为什么：插件需要能提供路由，后续功能才能整体放进插件；鉴权和作用域解析仍归核心，插件拿不到核心内部状态。
- 如何验证：服务端 `go test ./...`（`internal/engine` 的 `TestAdmissionConcurrentLimit` 在并行负载下超时一次，单独重跑通过）、插件模块测试、archguard、docguard；最小构建编译、无插件依赖，`internal/router` 与 `internal/handlers` 测试通过。引用搜索 HTTP 契约快照、OpenAPI 与路由列表未改。
