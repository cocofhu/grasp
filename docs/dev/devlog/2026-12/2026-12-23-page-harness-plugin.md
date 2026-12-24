# 2026-12-23 将 Page Harness 拆成可裁剪的预览插件

- 日期为 2026-12-23。
- 改动涉及 `plugins/page-harness/`、`plugins/http/`、`plugins/web/`、`cmd/gen-plugins/`、`cmd/grasp/`、`profiles/`、`web/` 和产品构建检查。
- 之前普通路径和独立预览域名分别注入选取器，Web 与 Go 各维护一份脚本。要单独移除预览工具栏，必须同时处理两条代理路径、公共路由和静态资源。
- 新插件从 HTTP 获取 `http.page-harness`，注册一份脚本和页面标记。HTTP 保留代理、存储隔离和票据校验。生成器把同一份产品选择传给 Go 和 Vite，裁剪时移除路由、OpenAPI 响应定义和前端资源，Web 停止请求抽屉票据。四个默认产品继续提供原功能，并保留与旧数据库匹配的产品标识。
- 在测试机上运行 Go 全量测试、集群测试、浏览器用例以及四个默认产品的 `--verify --smoke`。逐个用旧版、新版、旧版初始化同一份数据库，核对安装标识和表结构指纹。另用 `cmd/gen-plugins/testdata/without-page-harness.yaml` 保留 Web、删除插件源码后构建并启动，核对脚本、路由和产品清单。
