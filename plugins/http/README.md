# HTTP 与 WebSocket 接入

[HTTP](plugin.yaml) 在所有产品中提供服务端路由、中间件和会话事件流。即使构建时移除浏览器应用，服务端 API 仍然可用。

[Register](plugin.go) 通过 `Inputs` 接收账户、凭据、模型配置和 MCP 传输等接口。`Outputs.Handlers` 按节点独立创建，HTTP 和登录计时器由 `env.OnStart` 启动，节点关闭时逆序停止。Web 可以通过 `http.frame-ancestors` 设置页面嵌入策略。`Connect` 收齐项目扩展并关闭 Web 与 Page Harness 的登记。宿主在项目恢复和 SSH 初始化后调用 `Router`，一次传入包含预览服务的[运行依赖](handlers/runtime.go)。缺少必需接口或重复提交会返回错误。禁用 SSH 网关时仍可管理 SSH 公钥。

## 从请求找到实现

服务端通过 [RouteInputs.Router](router/router.go) 创建路由。生成器从各插件的 `Outputs` 填充路由各自的 `Inputs`。独立测试调用 `RouteInputs.Router` 时，在挂载前填好待测路由的输入。插件通过 `g.HasPart` 判断当前清单是否选中指定来源。可信代理范围由 `Inputs.TrustedProxies` 提供。

- [Projects](../projects/routes/routes.go) 从 `Projects.Repositories` 取得仓库目录，[Conversation](../conversation/routes/routes.go) 从 `Conversation.Notifications` 取得通知服务。HTTP 负责提供请求身份、错误响应，以及仓库操作的审计和活跃会话数查询。
- [Agent](../agent/routes/routes.go) 的目录和版本操作只使用 `Agent.Catalog`。HTTP 的 [AgentCatalog](handlers/handlers.go) 只供嵌入页查询有效模型、整套 Agent 导入导出使用。
- [Identity](../identity/routes/routes.go) 在挂载时一次绑定账户公钥处理器。SSH 网关状态用同一份公钥服务检查当前用户是否已有公钥。移除网关仍保留账户公钥的三个端点。
- [router.go](router/router.go) 建立公共、已登录、会话和嵌入分组，统一应用中间件。Agent、Projects、Identity、Conversation、Sandbox 和 Agent Loop 在各自的 `routes` 目录登记端点。跨服务的请求上下文和流式传输仍由 [handlers](handlers/) 提供。
- 可裁剪功能通过[生成的挂载表](router/mounts_gen.go) 调用各自的 `routes.Mount`。例如[工作区改动](../workspace-changes/routes/routes.go)自己定义授权分组和路径。
- [Page Harness](../page-harness/README.md) 通过 `http.page-harness` 安装页面工具栏。两种预览共用一份脚本，HTTP 处理域名路由与内容安全策略。启用聊天抽屉时，HTTP 把票据和嵌入会话校验交给[可选接口](mount/page_harness.go)。
- 浏览器首页和静态资源由 [Web](../web/README.md) 挂载。排查首页访问与 API 访问时分别检查对应入口。

## Runner 受限监听

[RouteInputs.Runner](router/runner.go) 单独创建路由表。它只注册平台 MCP POST 和已选中的产物引用 GET。插件生成器按构建配置绑定 Reference 的固定版本下载处理器，不能添加其他路径。两项都要求当前轮次授权。诊断命名空间、浏览器认证、预览域名、中间件、控制和启动包读取器均不挂载在这里。

## 新增路由

在所属插件声明方法与路径，选择合适的鉴权分组，并同步维护所属插件的 OpenAPI 和相关契约测试。重新运行 [gen-plugins](../../cmd/gen-plugins/) 后检查挂载结果。路由分工与边界见 [MODULE.md](MODULE.md)。

## OpenAPI 与浏览器边界

[文档头](openapi/document.yaml) 提供版本、服务器前缀和标签。[共用组件](openapi/components/) 定义通用响应、错误、鉴权和参数。本插件的[路径](openapi/paths/)包括健康检查、维护状态和文件读取。业务操作由对应插件在自己的 `openapi/` 目录声明，具体组合规则见[契约说明](openapi/README.md)。

HTTP 负责请求分发和响应策略。静态应用由 [Web](../web/README.md) 交付，页面由各业务插件登记。HTTP 没有 Vue 路由入口。[服务端提示](messages/)随请求处理，[错误清单](errors.yaml)中的码由[浏览器词典](locales/)翻译。

## 边界与评审

协议层负责鉴权上下文、连接、路由分组及统一响应。新业务处理优先通过所属插件的路由输入接收服务。检查清单、挂载点和 OpenAPI 是否属于同一操作的所有者。去掉一个可选来源后，对照实际路由与文档，避免暴露永久不可用的专属入口。

## 验证

在仓库根目录验证契约组合、健康检查、跨域预检和未知 API 路径的 404 响应。最后一条命令核对 Web 类型，首次运行前请执行 `npm --prefix web ci`。

```bash
go test ./internal/openapi -count=1
go test ./plugins/http/router -run '^TestNewBuildsAndCORS$' -count=1
(cd web && npm run check:openapi)
```
