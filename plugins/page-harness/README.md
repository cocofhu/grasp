# Page Harness 页面工具栏

Page Harness 给 HTML 预览提供元素选取、浮动聊天和产物预览。四个默认产品都提供脚本。`full` 和 `development` 能打开工具栏。`headless` 和 `minimal` 没有 Web 页面，保留预览和本地取点，选中元素后显示它在文档中的路径。

## 注册与脚本

[清单](plugin.yaml) 声明公共路由 `GET /preview-pick.js`。[Register](plugin.go) 的 `Inputs.Install` 由 [HTTP 插件](../http/plugin.go) 通过 `http.page-harness` 提供。服务节点在创建路由器前安装一次页面增强。只有同时选择 Web 和 Page Harness，[抽屉](parts/embed/install.go) 才通过存储服务连接数据库。新库只在这种组合下创建 `embed_tickets` 和 `embed_sessions`。

[脚本](assets/preview-pick.js) 是唯一源文件。Go 用 `go:embed` 内嵌，[公共路由](routes/routes.go) 和预览域名共用这份字节。[Vite](../../web/vite-plugins/pageHarness.ts) 按产品选择从同一文件提供开发服务并生成静态资源。更新共享图标时，在 `web` 目录运行 `npm run build:preview-icons`。

## 两种预览

- 普通路径由 [HTTP 重写器](../http/handlers/preview_pick.go) 在 HTML 中加入脚本。基础路径改写和存储隔离独立运行。路径页在隔离的来源中运行，只在页面内显示选中元素的路径，不会恢复聊天抽屉或请求票据。
- 独立预览域名先由 [HTTP 代理](../http/handlers/preview_expose.go) 核对预览注册和目标地址。HTTP 处理内容安全策略，通过同源路径 `/__grasp/preview-pick.js` 返回脚本。

只有同时选中 Web 和 Page Harness 时，两种预览才在注入的脚本标签添加 `data-grasp-web`。[生成器](../../cmd/gen-plugins/product.go) 用同一条件选取嵌入页、服务端路由和产品 OpenAPI。单独选中 Page Harness 时，取点结果只在本页显示，脚本忽略缓存的聊天会话，服务端不挂载抽屉入口。聊天页就绪后通过 `grasp-embed:ready` 声明是否支持产物。未明确声明支持时不会打开产物 iframe。

## 如何移除

从产品清单的 `plugins` 删除 `page-harness`，重新生成并构建产品。可参考[保留 Web 的裁剪清单](../../cmd/gen-plugins/testdata/without-page-harness.yaml)。两条路径都停止注入，主站路由和产品 OpenAPI 移除脚本与嵌入接口。Web 保留普通页面，移除聊天、图片、演示与产物嵌入页，直接打开预览时不申请抽屉票据。独立域名的脚本与 `/__grasp/embed-origin` 两个保留路径返回 404，旧请求不会被转发给应用。基础预览和桌面控制仍可使用。

## 脚本与宿主通信

此插件直接在预览文档中执行脚本，无需 `web/plugin.ts` 或独立 Vue 页面。[脚本契约测试](web/previewPickScript.test.ts)直接核对会话插件的消息名称和[选取长度限制](../conversation/web/contracts/previewPickUrl.ts)。[抽屉协议](../conversation/web/contracts/embedChat.ts)和[嵌入聊天页](../conversation/web/views/EmbedSessionChatView.vue)归 Conversation。工具栏在[脚本](assets/preview-pick.js)内选择中英文，独立预览页无需加载主应用词典。

[OpenAPI 路径](openapi/paths/pageharness.yaml) 使用 `pageharness` 标签，[脚本响应](openapi/components/responses.yaml) 与插件一起裁剪。校验页面协议或图标变更时，运行 [脚本测试](web/previewPickScript.test.ts)。

## 边界与评审

本插件负责工具栏交互、[票据签发与一次性兑换](embed/MODULE.md)、嵌入会话鉴权和 WebSocket 重验。HTTP 提供 HTML 注入、会话归属与当前沙箱查询，预览地址由[应用预览模块](../preview/MODULE.md)决定。分别检查保留 Web 而关闭工具栏、保留工具栏而关闭 Web 的产品，确认脚本请求、聊天入口及票据申请符合对应的选择。

## 验证

前端测试使用 [Web 工程](../web/README.md) 的依赖，首次运行前在仓库根目录执行 `npm --prefix web ci`。

在仓库根目录执行以下命令。第三项在所选产品的真实节点装配中检查脚本内容和响应头。最后一项验证页面选取和抽屉通信。

```bash
go test ./plugins/page-harness/... ./plugins/http -count=1
go test ./plugins/http/handlers -run '^(TestServerPreviewHarness|TestSubdomainPickerBelongsToRegistration)$' -count=1
go test ./cmd/grasp -run '^TestCompiledRuntimeBindings$' -count=1
(cd web && npm test -- ../plugins/page-harness/web/previewPickScript.test.ts)
```
