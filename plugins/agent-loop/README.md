# Agent 任务执行与交接

[Agent Loop](plugin.yaml) 把一次用户提交变成会话中可执行、可取消、可恢复的轮次。所有构建配置都包含它。Agent 的定义和模型配置在 [Agent](../agent/README.md)，消息和回执在 [Conversation](../conversation/README.md)。

[Register](plugin.go) 从 `Inputs` 取得凭据、Agent 目录、队列、仓库、成员校验、MCP 和存储。`Outputs.Project` 通过 `agent-loop.project` 提供项目能力。引用插件通过窄接口取得查询范围。只有选中的来源才会请求 `GitHubReferences` 或 `ReferenceHistory`，沙箱驻留服务无需向会话暴露仓库凭据。宿主核对沙箱和会话引用后，先启动 [Agent 管理的 Codex 登录续期](../agent/codexlogin/MODULE.md)，再[启动应用预览](previews.go)。

[Project](project.go) 在 `Outputs.Connect` 中校验所选的交付、引用与工作区观察器，并接入 MCP 会话授权。`Outputs.LookupAttached` 供[引用插件](../reference/README.md)按当前会话和引用 ID 查询用户消息中保存的来源与版本。`Open` 一次性连接工作区、沙箱和会话。完成后宿主才开始恢复项目。

[会话绑定查询](execution/session/bindings.go) 逐次复核会话归属、成员资格和项目当前的沙箱。MCP 从正在运行的 Chat 读取 Token 和 Agent 的工具授权。注册时，[历史工具](history/tool.go) 绑定同一套查询和原始消息读取服务。生成的装配代码把 `Outputs.GetHistory` 交给会话工具，预览启动前即可读取。读取时再核对 Chat ID 和版本，防止重启前的绑定继续读到消息。

`Project.Open` 接入已交付的附件和沙箱上传脚本。[工作区查询](files.go)逐次核对会话当前分配的运行中沙箱，供 Artifact 读取文件。

`Project.StartPreview` 向 MCP 绑定应用登记、端口探测和代理所需的沙箱操作。选装的 [Desktop Browser](../desktop-browser/README.md) 可在端口登记后显示应用，独立停止桌面不影响已有登记。

## 应用预览地址

`Inputs.Preview` 提供启动时的配置快照。[地址策略](preview/policy.go) 按 Runner 选择路径代理或独立子域名。[配置校验](preview/settings/resolve.go) 在启动和重新加载时检查域名、端口及站点隔离要求。修改地址策略后需重启进程。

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

`set_preview` 登记端口时可以传入 `path`，例如 `/orders/42?tab=items`。省略时打开 `/`。会话保存带路径和查询参数的 `proxyUrl`。有独立域名时，预览服务从同一登记生成 `directUrl`，并为 [HTTP 代理](../http/handlers/preview_expose.go) 校验入站域名和登记归属。修改地址生成方式前请阅读[内部接口约定](preview/internal/address/SEAM.md)。

## 项目归属与执行

[创建](execution/session/create.go)和[重启](execution/session/lifecycle.go)会话时，Projects 使用当前操作者解析工作区，返回项目记录中的 `ProjectOwner`。Agent Loop 用这个内部值申请项目沙箱。会话创建请求仍按实际操作者去重，在发布事务中仍以原操作者复核项目。当前个人产品要求会话归属与运行环境匹配，恢复和派发继续复核账户状态与任务认领。

## 跟踪一条消息

1. [会话服务](execution/session/service.go) 接入项目、沙箱、Agent 目录、队列和成员检查。创建会话时确认工作区与模型，发送请求时通过[提交逻辑](execution/submit.go)进入队列。
2. [执行模块](execution/MODULE.md) 按会话处理轮次。即使两个会话共用同一工作区，取消其中一个也应只影响该会话的工作进程。
3. 断线后沿用原请求 ID 查询回执。排查重复回复时，对照[订阅](execution/subscription.go)、[恢复](execution/recovery_process.go)和队列中已有的记录。

## 插件提供的操作

[工具绑定](tools/tools.go) 把 `agent_handoff` 和 `set_preview` 加入 MCP。交接时，[接收方](execution/handoff/) 在新会话中执行明确的任务，沿用源工作区或创建独立副本。独立副本还需要 `workspace_create` 授权。[预览](preview/MODULE.md)维护应用登记和端口访问所需的会话状态。

## 浏览器与执行接口

用户在 [Conversation](../conversation/web/plugin.ts) 的页面上发起操作。Agent Loop 在服务端执行任务，没有独立的 Vue 页面。排查嵌入聊天请求或预览注册时，查看[会话操作](openapi/paths/conversationops.yaml)和[应用预览](openapi/paths/preview.yaml)的 OpenAPI 定义。预览工具栏脚本归 [Page Harness](../page-harness/README.md)。

[服务端消息](messages/) 供执行流程使用。[浏览器词典](locales/) 提供工具授权说明和[错误码](errors.yaml)对应的提示。更新同一项工具时，记得同步授权名称和说明。

## 边界与评审

负责决定何时派发、取消、恢复或交接。成员有效性由 Identity 提供，持久化执行权由 Conversation 队列提供。修改接管流程时，验证取消的任务不会复活，且在[唤醒前和提交前](execution/session/membership_test.go)重新检查成员资格。[Conversation 的执行记录](../conversation/queue/execution_records.go)分别在消息写入事务内检查有效及已过期的执行租约。会话只通过 [Sandbox 提供的读取与锁定接口](../sandbox/records/api/storage/execution.go)访问沙箱记录，预览只读取当前分配。测试用 [sessiontest.Stores](execution/session/sessiontest/stores.go) 在同一个测试库上装配这些依赖。

## 验证

在仓库根目录验证同一工作区的两个会话独立执行，取消或关闭一个会话后另一个仍能完成任务。

```bash
go test ./plugins/agent-loop/execution/session -run '^TestIndependentTurnsInOneWorkspace$' -count=1
go test ./plugins/agent-loop/preview/... ./cmd/grasp/config
go test ./plugins/http/handlers -run '^TestPreviewAddressRoundTrip$' -count=1
```
