# 2026-12-09（通知的 HTTP 处理器移入 notification/httpapi）

- 日期：2026-12-09
- 范围：`server/internal/notification/httpapi/`、`server/internal/handlers/`、`server/internal/router/router.go`、`server/modules/http.json`、`server/internal/archguard/allowlist.json`、`server/internal/notification/MODULE.md`
- 做了什么：
  - #1627 第一批。`GET /api/notifications`、`POST /api/notifications/read`、`POST /api/notifications/read-all` 的处理器和请求、响应结构从 `handlers` 移到新包 `notification/httpapi`，由 `Register(api, Config)` 在原位置按原顺序注册。会话账号、API 错误格式和共享错误由 HTTP 层通过 `Config` 传入（与 `artifact/httpapi` 相同的方式）。
  - `notificationUsername` 仍由 SSH 网关与 v1 处理器使用，保留在 `handlers`。
  - 新包登记在 `http` 模块；`internal/handlers` 的包行数上限从 14,558 降到 14,467。
- 为什么：按模块拆分 `handlers` 根包，先迁移依赖最少、HTTP 契约齐全的模块。
- 如何验证：通知 HTTP 契约快照（`TestM4NotificationHTTPContract`，经完整路由）与 `TestNotificationHandlersIsolationAndMarkAll` 通过，后者只改为通过 `Register` 装配；路由契约测试、archguard、docguard 通过；golangci-lint 0 issues。
