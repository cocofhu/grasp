# 浏览器入口与静态资源

[Web](plugin.yaml) 通过 HTTP 插件挂载浏览器首页、前端路由回退、字体和构建产物。`full` 和 `development` 包含浏览器入口。`headless` 和 `minimal` 只保留后端服务。

[Register](plugin.go) 通过 `Inputs.FrameAncestors` 接收宿主校验后的页面来源列表，调用 HTTP 提供的 `http.frame-ancestors` 设置页面策略。它的 `Outputs` 为空。实际页面路由由[生成的挂载表](../http/router/mounts_gen.go)接入，裁剪 Web 时两处调用一同移除。

## 代码和文件分别放在哪里

- [routes.Mount](routes/routes.go) 从运行目录下的 `./web/dist` 读取 `index.html`、`assets/`、`fonts/` 和图标，使用宿主提供的 `WorkspaceFrameAncestors()` 设置工作区嵌入策略。
- 登录插件提供会话状态和退出清理，安装页归 [Identity](../identity/web/contracts/InstallationPage.vue)。预览评论由 [Conversation](../conversation/web/contracts/htmlPreviewHost.ts) 接入，引用拖放由 [Reference](../reference/web/lib/referenceDrop.ts) 处理。外壳和通用组件通过注册接口使用这些行为，手写运行时代码的导入边界由 [ESLint](../../web/scripts/eslint-feature-plugins.mjs) 检查。
- [Vue 应用](../../web/src/) 在仓库根目录的 `web/` 下开发。功能插件的组件保留在各自的 `web/` 子目录，由[生成的注册表](../../web/src/plugins/registry.generated.ts) 选择。
- 需要编译前端时，在仓库根目录执行 `cd web && npm ci && npm run build`。部署时将 `web/dist` 放到服务进程能够按上述相对路径读取的位置。

## 排查刷新后出现的 404

前端页面路径可回退到 `index.html`。未命中的 API、MCP 和静态资源路径保留 404，避免浏览器把 HTML 当作 JSON 或字体。如果首页正常但样式丢失，先核对运行目录、静态文件路径和当前构建配置。

## 页面如何进入产品

仓库根目录的 [web](../../web/) 是统一的 Vue 工程。本插件只负责 Go 侧页面交付，没有自己的 `web/plugin.ts`。业务插件用 `web/plugin.ts` 声明页面、菜单、面板和功能。构建器根据产品清单生成[浏览器入口清单](../../web/src/plugins/selection.generated.ts)与[注册表](../../web/src/plugins/registry.generated.ts)。[路由器](../../web/src/router/index.ts)使用登记结果，页面在导航时加载。

- 新页面在所属插件登记，菜单项使用页面 ID。页面、菜单和会话面板的字段见[声明接口](../../web/src/plugins/api/web.ts)。
- 插件可使用宿主 [SDK](../../web/src/plugins/api/) 和[通用组件](../../web/src/components/ui/)。跨插件访问固定依赖时从 `@plugins/<名称>/web/contracts/` 导入。对可选功能，通过[注册结果](../../web/src/plugins/api/features.ts)读取能力并处理未选入的情况。
- [语言资源加载器](../../web/vite-plugins/pluginLocales.ts) 将入选插件的 `locales/zh-CN.json` 和 `locales/en.json` 合入宿主词典。翻译键冲突会使合并失败。新增业务页面时由对应插件维护标题、导航和页面文案。
- 本插件的 [OpenAPI](openapi/paths/web.yaml) 只描述首页、字体、图标和静态资源。业务 API 的路径及专用结构由相应插件维护，组合方式见 [HTTP 契约说明](../http/openapi/README.md)。

## 边界与评审

本插件负责静态文件、入口与前端路由回退。布局和插槽由前端宿主维护，业务导航、轮询、文案与清理动作由贡献它们的插件维护。新增页面时检查直接刷新、插件移除后的旧链接和退出登录三个路径。

## 验证

在仓库根目录验证首页的 GET、HEAD 和嵌入策略。Go 测试自行创建临时页面。首次运行浏览器相关检查时，先在仓库根目录执行 `npm --prefix web ci`。后续命令验证产品清单、插件类型、页面注册和中英文标签。

```bash
go test ./plugins/http/router -run '^TestApplicationRootHTTPContract$' -count=1
go run ./cmd/gen-plugins -check
(cd web && npm run check:plugins)
(cd web && npm test -- src/plugins/product.test.ts src/locales/pluginLocales.test.ts)
```
