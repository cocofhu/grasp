# 2026-12-26 嵌入预览按 Web 和 Page Harness 的组合启用

- 日期　2026-12-26
- 范围　#1836，`cmd/gen-plugins`、`plugins/http`、Identity、Agent、Agent Loop、Conversation、Artifact 和 Reference 的路由、`web/src/plugins`、会话与产物页面、`scripts/build-profile.py` 及产品文档。
- 做了什么　生成器用同一个条件选取 Gin 嵌入分组、浏览器页面和产品 OpenAPI。缺少任一插件时，移除聊天、图片、演示和产物页面及其接口，不再挂载仅用于拒绝请求的处理器。应用代理始终可用，取点脚本只依赖 Page Harness。认证、票据协议和表结构保持原样。
- 为什么　只判断 Web 会让没有页面工具栏的产品仍向客户端公布 21 个嵌入操作。只在请求时拒绝访问也会让实际路由表与产品清单不一致。
- 如何验证　用 `scripts/build-profile.py` 分别构建 `full`、`without-page-harness`、`headless` 和 `core-only`。各配一套空 PostgreSQL 库、Runner 和模拟 S3，逐项请求[完整清单](../../../../cmd/gen-plugins/product_test.go)中的 21 个操作。四组分别保留 21、0、0、0 个操作，取点脚本分别返回 200、404、200、404。用 [TestRoutesContract](../../../../plugins/http/router/routes_contract_test.go) 核对实际挂载，`TestPreviewProxySuccess` 验证到本地 HTTP 应用的转发。默认产品的 `profile.json` 和 `openapi.json` 与改动前逐字节一致。
