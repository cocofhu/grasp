# 组合 OpenAPI 契约

[文档头](document.yaml)定义版本、服务器前缀和公开标签。各插件在自己的 `openapi/` 目录下维护路径和组件。[聚合器](../../../internal/openapi/)供 Go 产品生成、Gin 路由契约测试和 Web 类型生成共用。

| 文件 | 归属与检查 |
| --- | --- |
| `plugins/<name>/openapi/paths/<module>.yaml` | 由提供路由的插件维护。文件名对应已有 OpenAPI 标签，每个路径只在一处定义。插件的可选挂载路由须和 `plugin.yaml` 中的 `routes` 一一匹配。 |
| `plugins/<name>/openapi/components/<group>.yaml` | 由拥有数据的插件维护。文件名是 `schemas`、`parameters`、`responses` 等组件分组，文件顶层直接列出命名组件。 |
| [HTTP 共用组件](components/) | 多处共用的请求条件、下载响应、鉴权方案和错误结构。业务专用结构留在对应插件。 |

Page Harness 的 [`GET /preview-pick.js`](../../page-harness/openapi/paths/pageharness.yaml) 使用操作名 `getPreviewPickScript` 和标签 `pageharness`，脚本的[响应定义](../../page-harness/openapi/components/responses.yaml)随插件一起裁掉。[Agent Loop 的普通预览路由](../../agent-loop/openapi/paths/preview.yaml)使用 `preview` 标签。文件的归属决定参与哪些产品，标签决定已有客户端接口分组。

新增操作需提供全局唯一的 `operationId` 和一个匹配文件名的标签。聚合器应用操作、路径和文档级的服务器前缀，检查 HTTP 方法及路径参数形状是否冲突。CONNECT 通过 `x-oai-additionalOperations` 声明。组件间使用形如 `#/components/schemas/Error` 的本地引用，YAML 锚点仅在同一文件内复用。

## 本地验证

在仓库根目录执行以下命令。第一条命令输出完整的源契约，最后一条检查已提交的浏览器类型。

```bash
go run ./cmd/gen-openapi > /tmp/grasp-openapi.json
go test ./internal/openapi ./cmd/gen-plugins ./plugins/http/router
(cd web && npm run gen:openapi && npm run check:openapi)
```

发布构建在隔离目录中运行 `go run ./cmd/gen-plugins -manifest profiles/<name>.yaml -product <dir>`。生成器只读取入选目录，按 Reference 来源收窄提交和搜索结构，再从操作的引用和授权要求出发，保留可达组件。循环引用只访问一次。构建脚本在物理删除未选插件和来源后再次核对 `profile.json` 与 `openapi.json`。

Web 在发布目录中运行 `npm run gen:openapi -- --spec <dir>/openapi.json`，再检查类型并构建页面。开发环境的 `npm run gen:openapi` 使用完整契约，并额外生成只含引用数据结构的 `reference.d.ts`，供历史消息和跨产品草稿读取。当前能否选择和提交某个来源由入选插件的注册结果决定。
