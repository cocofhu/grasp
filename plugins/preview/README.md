# 应用预览与反馈

[Preview](plugin.yaml) 管理会话的应用端口、外部链接、访问地址和用户反馈。所有产品都选用它，包括没有桌面、工具栏或 Web 的 Core 组合。产物版本与固定预览由 [Artifact](../artifact/README.md) 管理。

## 装配和数据归属

[Register](plugin.go) 从 Storage 取得数据库和附件存储，从 Agent 取得工具授权查询，从 Conversation 取得 `PreviewQueries` 用于目录分页和会话回收，并按启动配置创建地址策略。它通过 `preview.issues` 向 HTTP 提供[反馈接口](api/feedback.go)。[新库模型](schema/tables.go) 只由本插件声明，`session_preview_ports` 每个会话保留一条当前登记，`preview_issues` 按会话保存反馈。初始化使用新产品清单，重启后继续从同一数据库读取。

[宿主](../../cmd/grasp/services.go) 恢复项目和会话后调用 `Outputs.Open`。预览服务通过 `agent-loop.project` 取得[会话分配查询](../agent-loop/workspace_access.go)，通过沙箱管理器解析当前上游。HTTP 代理直接读取这个服务的登记。路径和独立子域名请求都使用登记的沙箱、所属池和端口。健康探测和实际请求分别向本池 Gateway 申请应用流，绑定同一次启动。开流前会复核会话与登记，旧登记不能借用替换后的入口。外部链接由浏览器直接打开。停止项目时解除工具绑定，保留数据库中的登记。

[工具提供方](tools/tools.go) 注册 `set_preview`，校验会话令牌和当前授权，再通过 `preview.set-preview` 调用[登记操作](set_preview.go)。[端口登记](registration.go) 会探测应用并检查监听进程能否脱离 Agent 终端运行。保存成功后，选装的 [Desktop Browser](../desktop-browser/README.md) 通过 `preview.desktop` 显示应用。外部 URL 可独立登记。替换失败时原入口继续生效。两种登记都只更新当前会话的应用入口，已固定的产物由 `pin_artifact` 单独管理。

`set_preview` 返回可用的直连地址、沙箱桌面地址和代理地址。监听进程的 PID 只记录在服务端，健康状态由探测结果决定。使用「新标签打开」时，支持网页选取的页面可从对话抽屉把元素信息随消息发送。预览面板已移除单独的反馈框，`preview-issues` 接口仍支持创建、列出和删除已有会话的反馈。

两个会话即使共享沙箱，也各自校验工具令牌，分别登记预览。HTTP 先校验登录用户对会话的访问权，反馈列表和删除操作都限定在请求的会话内。详见[模块约束](MODULE.md)。

## 应用预览地址

`Inputs.Preview` 提供启动时的配置快照。[地址策略](policy.go) 按 Gateway 选择路径代理或独立子域名。[配置校验](settings/resolve.go) 在启动和重新加载时检查域名、端口及站点隔离要求。修改地址策略后需重启进程。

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
  default_pool: local
  pools:
    - id: local
      control_url: http://127.0.0.1:8090
      api_key_env: GRASP_GATEWAY_SECRET
    - id: private
      control_url: https://gateway.example.org
      api_key_env: PRIVATE_GATEWAY_SECRET
      preview_expose:
        strategy: none
```

- 在 `auto` 下，配置了子域名基址的 Gateway 使用独立域名。未配置基址时仍可使用普通路径预览。
- `subdomain` 要求有效的 DNS 基址。生产环境使用 HTTPS，并与平台使用不同的可注册域。
- `none` 关闭独立域名。当前示例中 `private` 会覆盖默认策略。
- `GRASP_PREVIEW_EXPOSE_STRATEGY` 和 `GRASP_PREVIEW_EXPOSE_SUBDOMAIN_BASE_URL` 可以覆盖文件中的全局默认值。

`set_preview` 登记端口时可以传入 `path`，例如 `/orders/42?tab=items`。省略时打开 `/`。会话保存带路径和查询参数的 `proxyUrl`。有独立域名时，预览服务从同一登记生成 `directUrl`，并为 [HTTP 代理](../http/handlers/preview_expose.go) 校验入站域名和登记归属。修改地址生成方式前请阅读[内部接口约定](internal/address/SEAM.md)。

## 验证

在仓库根目录运行以下命令。重启用例从空 SQLite 库开始，使用模拟 Gateway 和本地 HTTP 应用。

```bash
go test ./plugins/preview/... ./cmd/grasp/config
go test ./cmd/grasp/serverschema -run 'TestPreviewTableRegistration|TestProductBootstrapAndReopen' -count=1
go test ./cmd/grasp -run '^TestPreviewRestartAndIsolation$' -count=1
go test ./plugins/http/handlers -run '^Test(PreviewAddressRoundTrip|PreviewApplicationStreams|PreviewIssueHandlers|SetPreviewReplacementPreservesPinnedArtifact)$' -count=1
```

## 会话缩略图

项目主页的预览按已授权的会话列出并支持工作区筛选。会话设置本地应用后，控制面复核当前登记和运行实例，经现有 Gateway 执行流让 Runner 调用 Runtime 的 `bin/preview-shot.mjs`。脚本只接收端口和登记路径，使用临时 Chromium 用户目录独立渲染，输出三档 WebP。无浏览器、旧运行包、登录页或外部链接时仍可打开原入口。列表和图片读取不会请求唤醒。

截图可能包含业务数据。每个项目可关闭自动截图，也可单独清理。对象保存在私有存储，读取前验证会话归属、登记 ID 和图片版本。刷新期间旧图仅限同一次登记。失效任务可在租约超时后手动重试。升级时同步更新 Server、Runtime 及数据库，现有沙箱重建后才拥有新脚本。

项目预览列表在分页前按当前账号、项目和工作区筛选，不受侧栏最近 200 条历史的限制。关闭会话会保留登记。删除会话或工作区中的会话后，服务会撤销失效登记并回收图片。文件存储暂时不可用时保留回收记录，下次启动或删除会话后重试。
