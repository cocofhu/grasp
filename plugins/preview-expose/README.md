# Preview Expose 预览地址策略

`preview-expose` 决定每个 Runner 上的应用能否获得独立预览域名，并为 HTTP 代理和 MCP 工具提供同一套策略。[清单](plugin.yaml) 将它声明为服务端插件，四个默认产品都包含它。[页面工具栏](../page-harness/README.md) 可以单独移除。

## 注册和配置

[Register](plugin.go) 从 `Inputs.Config` 读取宿主在启动时提取的 `PolicyOptions`。[settings](settings/resolve.go) 将全局设置与每个 Runner 的覆盖值合并，验证域名、端口及站点隔离要求。启动和重新加载配置都会先校验这些值。修改预览策略后重启进程以启用新策略，避免已签发的地址在运行期间改变含义。

```yaml
server:
  public_advertise: https://grasp.example.com
  deployment_mode: production
preview:
  expose:
    strategy: auto
    subdomain:
      base_url: https://apps.other-site.com
sandbox:
  default_runner: local
  runners:
    - id: local
      api_key_env: GRASP_RUNNER_SECRET
    - id: private
      api_key_env: PRIVATE_RUNNER_SECRET
      preview_expose:
        strategy: none
```

- 在 `auto` 下，配置了子域名基址的 Runner 使用独立域名。未配置基址时仍可使用普通路径预览。
- `subdomain` 要求有效的 DNS 基址。生产环境使用 HTTPS，并与平台使用不同的可注册域。
- `none` 关闭独立域名。当前示例中 `private` 会覆盖默认策略。
- `GRASP_PREVIEW_EXPOSE_STRATEGY` 和 `GRASP_PREVIEW_EXPOSE_SUBDOMAIN_BASE_URL` 可以覆盖文件中的全局默认值。

## 依赖和生命周期

生成器将 `Outputs.Selector` 通过 `preview-expose.selector` 注入 [MCP](../mcp/plugin.go) 和 [HTTP](../http/plugin.go)。MCP 根据 Runner 和当前注册信息生成预览地址。HTTP 识别入站域名并核验预览登记，共用同一规范化来源的 Runner 复用同一入站处理器。插件无需数据库、Redis 或后台任务。提供者约束及扩展方法见[接口说明](api/SEAM.md)。

## 用户看到的预览从哪里来

此插件只提供地址选择策略，无需单独的 Vue 页面、浏览器词典或 OpenAPI 路径。应用预览的[接口契约](../agent-loop/openapi/paths/preview.yaml)由 Agent Loop 维护，入口校验和代理在 [HTTP](../http/handlers/preview_expose.go)。页面选取与浮动聊天由 [Page Harness](../page-harness/README.md) 注入。排查「能打开预览但没有工具栏」时，先核对产品是否选入该插件。

## 边界与评审

预览地址和暴露范围由本插件统一决定。HTTP 代理与 MCP 工具应在同一 Runner 配置下得到一致结果。界面脚本由 Page Harness 维护。裁掉工具栏后，地址策略与访问边界应保持不变。

## 验证

在仓库根目录运行以下命令。

```bash
go test ./plugins/preview-expose/... ./cmd/grasp/config/... -count=1
go test ./plugins/mcp/host ./plugins/http/handlers -run 'Preview|Subdomain' -count=1
go test ./cmd/grasp -run '^TestCompiledRuntimeBindings$' -count=1
```
