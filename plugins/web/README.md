# 浏览器入口与静态资源

[Web](plugin.yaml) 通过 HTTP 插件挂载浏览器首页、前端路由回退、字体和构建产物。`full` 和 `development` 包含浏览器入口。`headless` 和 `minimal` 只保留后端服务。

[Register](plugin.go) 通过 `Inputs.FrameAncestors` 接收宿主校验后的页面来源列表，调用 HTTP 提供的 `http.frame-ancestors` 设置页面策略。它的 `Outputs` 为空。实际页面路由由[生成的挂载表](../http/router/mounts_gen.go)接入，裁剪 Web 时两处调用一同移除。

## 代码和文件分别放在哪里

- [routes.Mount](routes/routes.go) 从运行目录下的 `./web/dist` 读取 `index.html`、`assets/`、`fonts/` 和图标，使用宿主提供的 `WorkspaceFrameAncestors()` 设置工作区嵌入策略。
- [Vue 应用](../../web/src/) 在仓库根目录的 `web/` 下开发。功能插件的组件保留在各自的 `web/` 子目录，由[生成的注册表](../../web/src/plugins/registry.generated.ts) 选择。
- 需要编译前端时，在仓库根目录执行 `cd web && npm ci && npm run build`。部署时将 `web/dist` 放到服务进程能够按上述相对路径读取的位置。

## 排查刷新后出现的 404

前端页面路径可回退到 `index.html`。未命中的 API、MCP 和静态资源路径保留 404，避免浏览器把 HTML 当作 JSON 或字体。如果首页正常但样式丢失，先核对运行目录、静态文件路径和当前构建配置。

## 验证

在仓库根目录验证首页的 GET、HEAD 和嵌入策略。测试通过 HTTP 路由加载 Web 插件，自行创建临时页面，无需预先构建前端。

```bash
go test ./plugins/http/router -run '^TestApplicationRootHTTPContract$' -count=1
```
