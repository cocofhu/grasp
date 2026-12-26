# 应用预览与反馈

[Preview](plugin.yaml) 管理会话的应用端口、外部链接、访问地址和用户反馈。所有产品都选用它，包括没有桌面、工具栏或 Web 的 Core 组合。产物版本与固定预览由 [Artifact](../artifact/README.md) 管理。

## 装配和数据归属

[Register](plugin.go) 从 Storage 取得数据库和附件存储，从 Agent 取得工具授权查询，并按启动配置创建地址策略。它通过 `preview.issues` 向 HTTP 提供[反馈接口](api/feedback.go)。[新库模型](schema/tables.go) 只由本插件声明，`session_preview_ports` 每个会话保留一条当前登记，`preview_issues` 按会话保存反馈。初始化使用新产品清单，重启后继续从同一数据库读取。

[宿主](../../cmd/grasp/services.go) 恢复项目和会话后调用 `Outputs.Open`。预览服务通过 `agent-loop.project` 取得[会话分配查询](../agent-loop/workspace_access.go)，通过沙箱管理器解析当前上游。MCP 的 `set_preview` 与 HTTP 代理共用这个服务。停止项目时解除本地绑定，保留登记。选装的 [Desktop Browser](../desktop-browser/README.md) 可以独立停止。

两个会话即使共享沙箱，也各自校验工具令牌，分别登记预览。HTTP 先校验登录用户对会话的访问权，反馈列表和删除操作都限定在请求的会话内。详见[模块约束](MODULE.md)。

## 应用预览地址

`Inputs.Preview` 提供启动时的配置快照。[地址策略](policy.go) 按 Runner 选择路径代理或独立子域名。[配置校验](settings/resolve.go) 在启动和重新加载时检查域名、端口及站点隔离要求。修改地址策略后需重启进程。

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

`set_preview` 登记端口时可以传入 `path`，例如 `/orders/42?tab=items`。省略时打开 `/`。会话保存带路径和查询参数的 `proxyUrl`。有独立域名时，预览服务从同一登记生成 `directUrl`，并为 [HTTP 代理](../http/handlers/preview_expose.go) 校验入站域名和登记归属。修改地址生成方式前请阅读[内部接口约定](internal/address/SEAM.md)。

## 验证

在仓库根目录运行以下命令。重启用例从空 SQLite 库开始，使用模拟 Runner 和本地 HTTP 应用。

```bash
go test ./plugins/preview/... ./cmd/grasp/config
go test ./cmd/grasp/serverschema -run 'TestPreviewTableRegistration|TestProductBootstrapAndReopen' -count=1
go test ./cmd/grasp -run '^TestPreviewRestartAndIsolation$' -count=1
go test ./plugins/http/handlers -run '^TestPreview(AddressRoundTrip|IssueHandlers)$' -count=1
```
