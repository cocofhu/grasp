# Page Harness 页面工具栏

Page Harness 给 HTML 预览提供元素选取、浮动聊天和产物预览。现有的 `full`、`development`、`headless`、`minimal` 都保留此能力。插件与 Web 外壳可以独立选择，只有配套的聊天页面和有效票据都可用时才能使用聊天抽屉。

## 注册与脚本

[清单](plugin.yaml) 依赖 HTTP，声明公共路由 `GET /preview-pick.js`。[Register](plugin.go) 的 `Inputs.Install` 由 [HTTP 插件](../http/plugin.go) 通过 `http.page-harness` 提供。服务节点在创建路由器前安装一次页面增强。`Outputs` 为空，插件不连接数据库或 Redis，也不启动后台任务。

[脚本](assets/preview-pick.js) 是唯一源文件。Go 用 `go:embed` 内嵌，[公共路由](routes/routes.go) 和预览域名共用这份字节。[Vite](../../web/vite-plugins/pageHarness.ts) 按产品选择从同一文件提供开发服务并生成静态资源。更新共享图标时，在 `web` 目录运行 `npm run build:preview-icons`。

## 两种预览

- 普通路径由 [HTTP 重写器](../http/handlers/preview_pick.go) 在 HTML 中加入脚本。基础路径改写和存储隔离独立运行。
- 独立预览域名先由 [HTTP 代理](../http/handlers/preview_expose.go) 核对预览注册和目标地址。HTTP 保持内容安全策略处理、会话与票据校验，通过同源路径 `/__grasp/preview-pick.js` 返回脚本。

## 如何移除

从产品清单的 `plugins` 删除 `page-harness`，重新生成并构建产品。可参考[保留 Web 的裁剪清单](../../cmd/gen-plugins/testdata/without-page-harness.yaml)。两条路径都停止注入，主站路由和产品 OpenAPI 移除脚本接口，Web 不再为直接打开页面申请抽屉票据。独立域名的脚本与 `/__grasp/embed-origin` 两个保留路径返回 404，旧请求不会被转发给应用。基础预览和桌面控制仍可使用。

原有四个产品保留安装标识兼容性。移除插件会改变产品标识，需使用独立的安装和数据库。

## 验证

在仓库根目录执行以下命令。最后一项在所选产品的真实节点装配中检查脚本内容和响应头。

```bash
go test ./plugins/page-harness ./plugins/http -count=1
go test ./plugins/http/handlers -run '^(TestServerPreviewHarness|TestSubdomainPickerBelongsToRegistration)$' -count=1
go test ./cmd/grasp -run '^TestCompiledRuntimeBindings$' -count=1
```
