# 产物版本与文件交付

[Artifact](plugin.yaml) 把会话生成的文件保存为可查阅和下载的版本，支持通过 MCP 把指定版本发送到回复中。`full`、`headless` 和 `development` 包含该插件，`minimal` 移除它的路由、工具和表注册。

[路由](routes/routes.go)和 [MCP 宿主](../mcp/plugin.go)通过 `artifact.service` 绑定同一份产物服务。宿主校验会话与权限后，[工具](tools/tools.go)从 [ArtifactAccess](../mcp/api/artifacts.go) 取得本次调用的产物服务和文件交付能力。[产物读写](tools/actions.go)、[文件发送](tools/files.go)和[本地诊断会话](httpapi/doctor.go)随插件一起装配和裁剪。

## 注册时有哪些输入和输出

[生成的装配代码](../../cmd/grasp/plugins_gen.go) 从 [Storage](../storage/plugin.go) 取得数据库和文件大小上限，从 [Conversation](../conversation/plugin.go) 取得会话锁和限定归属的查询。[plugin.go](plugin.go) 按类型接收数据库，按 `storage.max-file-bytes`、`conversation.lock-session`、`conversation.artifact-sessions` 和 `conversation.artifact-pins` 接收其他输入。缺少数据库、锁、查询或固定能力时注册失败。

[目录查询](internal/app/artifact.go)在当前事务中联接 Conversation 提供的 ID 和标题。会话归属、内部会话排除及只读历史由 Conversation 决定。Artifact 负责文件条件、版本、计数和分页。列表、按会话分组、按 ID 核对归属和引用检索都沿用该查询。写入锁用于序列化文件更新，调用者仍须校验具体操作的权限。

`Register` 构造一次服务，发布以下三个 `Outputs` 字段。

| 输出 | 谁使用 |
| --- | --- |
| `Outputs.Service` | MCP 与 HTTP 共用同一服务。目录、嵌入页与诊断会话都从 HTTP 绑定读取，重复构造路由沿用同一 MCP 宿主的诊断会话。 |
| [Outputs.References](../conversation/records/api/attachments/references.go) | Reference 的[产物来源](../reference/parts/artifact/actions.go)用它搜索、固定版本并读取文件 |
| [Outputs.Provider](../conversation/records/api/attachments/plugin.go) | 插件通过[工作区绑定](workspace.go)解析来源文件，宿主提供授权后的会话、目录与文件读取能力 |

## 追踪文件版本

- 同一产物在不同版本间保留 ID。HTTP 查询历史版本先核对用户归属，MCP 投递先按 ID 查会话。两者都只打开目标版本，当前文件缺失时仍可访问完好的历史版本。保存和打开指定版本见[版本服务](internal/app/file_revisions.go)。
- `list_artifacts` 返回 ID 和当前版本。`pin_artifact` 按 `artifact_id` 核对会话后打开文件，指定 `revision` 时只打开该版本，省略时跟随最新版本。Conversation 在写入时复核会话归属、沙箱、聊天代次和令牌。固定操作独立于消息交付和应用预览。
- 写入和读取按完整名称匹配，保留首尾空格，拒绝全空白名称。[会话 ZIP 导出](httpapi/artifact_pack.go)在整理路径后分配唯一文件名，避免目录被移除或使用默认文件名时发生覆盖。
- [交付事务](internal/delivery/file_delivery.go) 负责将交付回执和原回复的附件一起写入。排查重复发送时，同时核对会话、版本和回执。
- 下载和预览的 HTTP 入口在 [routes](routes/)，工具绑定在 [tools](tools/tools.go)。数据归属和约束见 [存储约束](internal/MODULE.md)和[投递事务](internal/delivery/MODULE.md)。

## 产物页和会话面板

[浏览器入口](web/plugin.ts) 登记 `/artifacts`、`/embed/sessions/:sessionId/artifacts` 和设置菜单，向 `conversation.panel` 插槽贡献 `artifact.panel`，并提供 `artifact.preview`。[功能实现](web/feature.ts) 按需加载预览、附件和面板组件。会话侧通过[公开接口](../../web/src/plugins/api/artifact.ts)取得能力，插件从 [Conversation 的公开接口](../conversation/web/contracts/artifact-host.ts)取得预览容器和抽屉支持。

[请求客户端](web/lib/api/clients/artifactsClient.ts) 与[版本、下载及嵌入契约](openapi/paths/)一起维护。页面、导航和错误文案在 [locales](locales/)，服务端消息在 [messages](messages/)。移除插件时同时移除 `parts.reference` 中的 `artifact`。可参考[保留会话引用的裁剪清单](../../cmd/gen-plugins/testdata/web-without-artifact-with-reference.yaml)。裁剪后仍可打开基础资源预览。

## 边界与评审

文件版本和交付规则由 Artifact 决定，Conversation 维护消息中的引用，Reference 提供候选选择。验证同名文件再次写入后，旧消息仍能定位原版本。移除 Artifact 时，同时检查工具列表、上传脚本和仅用于产物的来源入口。

## 验证

前端测试使用 [Web 工程](../web/README.md) 的依赖，首次运行前在仓库根目录执行 `npm --prefix web ci`。

在仓库根目录验证缺少必要输入时注册失败、注入的查询被目录和引用共用，以及事务内可见的数据回滚后消失。

```bash
go test ./plugins/artifact -run '^Test(ProviderRequiresSessionOwner|CatalogUsesInjectedSessionScope|ArtifactCatalogTransaction)$' -count=1
(cd web && npm test -- ../plugins/artifact/web/views ../plugins/artifact/web/lib/api/clients)
```
