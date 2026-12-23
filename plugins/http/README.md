# HTTP 与 WebSocket 接入

[HTTP](plugin.yaml) 在所有产品中提供服务端路由、中间件和会话事件流。即使构建时移除浏览器应用，服务端 API 仍然可用。

[Register](plugin.go) 接收 `Inputs.CurrentConfig` 配置读取函数，为每次节点装配创建一组独立的 `Outputs`。Web 可以通过 `http.frame-ancestors` 设置页面嵌入策略。宿主在项目处理器就绪后调用 `Router`，按当前配置构建 HTTP 入口。

## 从请求找到实现

[router.New](router/router.go) 接收宿主组装的处理器和当前配置读取函数，区分预览域名与平台请求。平台路由安装中间件后，把不同访问范围的[路由组](mount/groups.go)交给所选插件。

- 核心 API 的路由从 [router.go](router/router.go) 进入，具体处理在 [handlers](handlers/)。会话订阅见 [chat_subscription.go](handlers/chat_subscription.go)。
- 可裁剪功能通过[生成的挂载表](router/mounts_gen.go) 调用各自的 `routes.Mount`。例如[工作区改动](../workspace-changes/routes/routes.go)自己定义授权分组和路径。
- [Page Harness](../page-harness/README.md) 通过 `http.page-harness` 安装页面工具栏。两种预览共用一份脚本，域名路由、票据校验和内容安全策略由 HTTP 处理。
- 浏览器首页和静态资源由 [Web](../web/README.md) 挂载。排查首页访问与 API 访问时分别检查对应入口。

## 新增路由

在所属插件声明方法与路径，选择合适的鉴权分组，并同步维护 [OpenAPI](../../server/openapi/) 和相关契约测试。重新运行 [gen-plugins](../../cmd/gen-plugins/) 后检查挂载结果。路由分工与边界见 [MODULE.md](MODULE.md)。

## 验证

在仓库根目录验证健康检查、跨域预检以及未知 API 路径的 404 响应。

```bash
go test ./plugins/http/router -run '^TestNewBuildsAndCORS$' -count=1
```
