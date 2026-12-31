# 产物版本与文件交付

[Artifact](plugin.yaml) 把会话生成的文件保存为可查阅和下载的版本，支持通过 MCP 把指定版本发送到回复中。`full`、`headless` 和 `development` 包含该插件，`minimal` 移除它的路由、工具和表注册。

[路由](routes/routes.go)和 [MCP 工具](tools/tools.go)共用 `artifact.service`。工具还直接接收 `artifact.delivery`。MCP 宿主校验本轮凭据和工具授权，标明调用是否来自受限范围。[产物读写](tools/actions.go)、[文件发送](tools/files.go)和[本地诊断会话](routes/doctor.go)随插件一起装配和裁剪。

## 注册时有哪些输入和输出

[生成的装配代码](../../cmd/grasp/plugins_gen.go) 从 [Storage](../storage/plugin.go) 取得数据库和文件大小上限，从 [Conversation](../conversation/plugin.go) 取得会话锁、归属查询、固定能力和回复写入接口。[注册时](plugin.go)还通过 `agent-loop.project` 接收[当前轮次和通知接口](../agent-loop/files.go)。项目打开会话后即可交付，预览服务独立启动。

[目录查询](internal/app/artifact.go)在当前事务中联接 Conversation 提供的 ID 和标题。会话归属、内部会话排除及只读历史由 Conversation 决定。Artifact 负责文件条件、版本、计数和分页。列表、按会话分组、按 ID 核对归属和引用检索都沿用该查询。写入锁用于序列化文件更新，调用者仍须校验具体操作的权限。

`Register` 构造一次服务，发布以下七个 `Outputs` 字段。

| 输出 | 谁使用 |
| --- | --- |
| `Outputs.RequireBase` | 通过 `artifact.require-base` 声明编辑器的扩展名，防止未携带版本的 Runner 上传覆盖已有文件。 |
| [Outputs.Writer](api/writer.go) | 可选编辑器通过 `artifact.writer` 申请有权限和版本校验的写入。 |
| `Outputs.Service` | MCP 与 HTTP 共用同一服务。产物路由直接接收服务实例，重复挂载时沿用同一 MCP 宿主的诊断会话。 |
| [Outputs.Delivery](internal/app/artifact_delivery.go) | 工具在写入前取得当前轮次。Runner 提供工作区文件流，发送前再次核对轮次。诊断会话只能读取固定的探针文件。 |
| [Outputs.Downloads](httpapi/file.go) | [引用下载路由](../reference/routes/routes.go)校验目标会话和令牌后，按引用固定的版本读取文件。请求中的 `revision` 无法覆盖该版本。 |
| [Outputs.References](../conversation/records/api/attachments/references.go) | Reference 的[产物来源](../reference/parts/artifact/actions.go)用它搜索、固定版本并读取文件 |
| [Outputs.Provider](../conversation/records/api/attachments/plugin.go) | Agent Loop 恢复会话时查询已交付的附件，并由 Runner 读取当前聊天工作区内的文件 |

## 由其他插件保存版本

在插件清单中依赖 `artifact`，在 `Inputs` 中声明 `Writer artifactapi.Writer` 并使用标签 `cap:"artifact.writer"`。从 `plugins/artifact/api` 导入类型。网页路由从认证上下文取得用户名，调用 `Write(ctx, sessionID, actor, change)`。工具处理器只用 MCP 宿主给出的会话和上下文调用 `WriteTurn(ctx, sessionID, change)`。不要把请求中的用户名或轮次当作凭据。

`Change` 包含文件名、读取流和必填的 `BaseRevision` 指针。新建时显式传 0，更新时传原始产物 ID 和编辑开始时的正整数版本。目标是当前会话下的原文件，同名重建、改名、版本陈旧都会返回 HTTP 409 和 `artifact_revision_conflict`。请保留草稿，由用户决定如何合并。不能用当前最新版本自动重试。

写入方负责事务。它在接收字节前校验权限，在会话命名空间锁内重新检查，再比较版本、归档和发布。提交后发送 `artifact` 事件，`action` 为 `changed`，不产生消息附件。其他节点通过可选 Redis 通知刷新，断线时由重连和资源轮询补读。编辑器在装配时可调用 `RequireBase(".draw")`。这样普通沙箱登记和按路径发送仍可创建该格式的文件、重试同一笔操作，但更新已存在的名称必须使用版本写入接口。其他扩展名保持原行为。

## 登记工作区文件

`register_artifact` 由 [Runner](../../sandbox-gateway/sandbox/internal/projectchat/artifact.go) 从 Chat 启动时绑定的目录打开普通文件。文件路径只在 Runner 使用。受限入口将文件名、操作号和 SHA-256 作为短 JSON-RPC 请求头，原始字节作为二进制请求体，长度由 Content-Length 指定。普通 MCP 请求和诊断凭据均无法登记文件。

[登记服务](internal/app/file_revisions.go)写入有大小上限的对象，核对长度和摘要后，锁住会话并复核原轮次授权。在同一事务中保存版本和 `artifact_registrations` 回执。相同会话、轮次和操作号只能对应同一个文件名和内容。重试原操作可以取回原版本，文件列表仍指向最新版本。登记不会改动预览或消息。

## 在当前会话发送

`send_artifact` 需要本轮唯一的 `operation_id`，可选 `caption`。传 `path` 和可选的 `name` 时，Runner 复用工作区文件检查和登记传输，服务端按发送权限登记后交付。传 `artifact_id` 时必填 `revision`，禁止混入路径或文件名。此时只打开当前会话的指定版本。

同一操作的并发上传在原 Runner 排队。Server 先核对登记回执，只有缺少回执时才读取请求体。登记成功后交付失败，原操作重试沿用登记版本。交付成功后丢失响应，重试返回原附件和说明。两条路径都不会授权其他会话。

工具回执、实时事件和历史消息中的 `deliveryId` 来自同一条交付回执。时间线据此识别重放。用不同操作号发送同一版本时，即便说明相同也会按顺序保留各次交付。旧消息可以没有这个字段。产物网格仍按文件和版本合并。

## 获取固定版本

[`get_artifact`](tools/get.go) 只接受 `artifact_id` 和正整数 `revision`，或单独的 `ref`。前者由 `CanGetArtifact` 核实当前会话的读取权限。后者另需 `read_reference`，由 `reference.reader` 在当前会话中重新解析已附加的引用，沿用其固定版本。两种方式都通过 `DescribeFile` 读取该版本的大小和摘要。

[Runner](../../sandbox-gateway/sandbox/internal/projectchat/get_artifact.go) 使用原轮次凭据在同一受限入口请求元数据和字节流。相同产物、版本和摘要的并发请求共用一次下载。只有收到完整流、长度和 SHA-256 均正确才发布副本。等待者单独复查权限，所有调用都在返回前重新核对平台授权和实际路径。撤权只影响后续获取，沙箱中的文件可以保留。

## 追踪文件版本

- 同一产物在不同版本间保留 ID。HTTP 查询历史版本先核对用户归属，MCP 投递先按 ID 查会话。两者都只打开目标版本，当前文件缺失时仍可访问完好的历史版本。保存和打开指定版本见[版本服务](internal/app/file_revisions.go)。
- `list_artifacts` 返回 ID 和可读版本。`pin_artifact` 按 `artifact_id` 核对会话后打开文件，指定 `revision` 时只打开该版本，省略时跟随最新版本。Conversation 在写入时复核会话归属、沙箱、聊天代次和令牌。固定操作独立于消息交付和应用预览。
- 写入和读取按完整名称匹配，保留首尾空格，拒绝全空白名称。[会话 ZIP 导出](httpapi/artifact_pack.go)在整理路径后分配唯一文件名，避免目录被移除或使用默认文件名时发生覆盖。
- [交付事务](internal/delivery/file_delivery.go) 负责将交付回执和原回复的附件一起写入。排查重复发送时，同时核对会话、轮次和操作号。
- 下载和预览的 HTTP 入口在 [routes](routes/)，工具绑定在 [tools](tools/tools.go)。数据归属和约束见 [存储约束](internal/MODULE.md)和[投递事务](internal/delivery/MODULE.md)。

## 按版本分享和撤回

在产物页选择版本，点「分享」，核对目标会话的标题和 ID。接收方只能读取选中的版本，不会收到新消息或自动运行任务。再次打开该版本的分享窗口可以撤回。其他版本的授权和用户明确附加到消息中的固定引用独立保留。已下载的副本不会被远程删除。

- 主会话和侧聊的产物组成同一个集合。列表和登记回执提供 `versionId`，按该 ID 取回文件仍需校验会话范围。
- 跨工作区的主动分享由用户在页面操作，固定版本可撤回。
- [页面分享](httpapi/sharing.go)由登录用户发起，[授权服务](internal/app/sharing.go)核对创建会话、接收会话组、业务域、用户和项目。MCP 的 `pin_artifact` 只固定产物，不向其他会话授权。重复授予幂等，读取时按产物 ID 和正整数版本合并来源。没有随着文件更新的授权，也不允许把收到的版本再分享。
- [会话读取](internal/app/readable.go)合并当前会话自有的最新版本（`local`）、其他会话主动分享的版本（`shared`）和当前上下文已发布的用户引用（`referenced`）。同一 ID 和版本只返回一次，保留各项来源和原引用 `ref`。受限工具调用只列自有最新版本。普通工具调用在分页前按 `read_reference` 授权决定是否包含引用来源与句柄，缺少该授权不影响主动分享或网页读取。仅有引用时要用 `get_artifact(ref)` 获取，不能凭 ID 和版本直接获取。
- [分页](internal/app/page.go)按 ID、版本号升序，先验权和筛选，再取一页。会话 `GET artifacts` 和 `list_artifacts` 都接受 `q`、`source`、`limit`（默认 24，范围 1–100）和 `cursor`。工具返回 `items` 和可选的 `nextCursor`，HTTP 数组通过 `X-Next-Cursor` 响应头给出后续游标。每页都会复核授权，边界项撤销后仍可翻页。
- 右侧面板从 `/resources` 取得同一可读集合，用于恢复标签和清理失效版本。搜索、来源筛选和大列表按页查询。缩略图、预览和下载只读取会话下的指定版本。JSON 文件按原名展示和预览，不根据正文里的文件名读取其他产物。收到的文件只能在可读版本间切换，自有文件可查询历史。个人产物库、会话打包和嵌入预览保留各自的可见范围。
- 页面使用 `/api/conversations/{id}/artifacts/{artifactId}/versions/{rev}` 下的 `GET shares` 查询直接接收者，`PUT shares/{target}` 和 `DELETE shares/{target}` 修改授权。接收者在自己的会话下使用 `GET download`，每次重新验权。

## 产物页和会话面板

[浏览器入口](web/plugin.ts) 登记 `/artifacts` 和设置菜单，向 `conversation.panel` 插槽贡献 `artifact.panel`，并提供 `artifact.preview`。选中 [Page Harness](../page-harness/README.md) 时还会登记 `/embed/sessions/:sessionId/artifacts`。[功能实现](web/feature.ts) 按需加载预览、附件和面板组件。会话侧通过[公开接口](../../web/src/plugins/api/artifact.ts)取得能力，插件从 [Conversation 的公开接口](../conversation/web/contracts/artifact-host.ts)取得预览容器和抽屉支持。

[请求客户端](web/lib/api/clients/artifactsClient.ts) 与[版本、下载及嵌入契约](openapi/paths/)一起维护。页面、导航和错误文案在 [locales](locales/)，服务端消息在 [messages](messages/)。移除插件时同时移除 `parts.reference` 中的 `artifact`。可参考[保留会话引用的裁剪清单](../../cmd/gen-plugins/testdata/web-without-artifact-with-reference.yaml)。裁剪后仍可打开基础资源预览。

## 边界与评审

文件版本和交付规则由 Artifact 决定，Conversation 维护消息中的引用，Reference 提供候选选择。验证同名文件再次写入后，旧消息仍能定位原版本。移除 Artifact 时，同时检查工具列表、登记权限和仅用于产物的来源入口。

## 验证

前端测试使用 [Web 工程](../web/README.md) 的依赖，首次运行前在仓库根目录执行 `npm --prefix web ci`。

在仓库根目录验证缺少必要输入时注册失败、注入的查询被目录和引用共用，以及事务内可见的数据回滚后消失。

```bash
go test ./plugins/artifact -run '^Test(ProviderRequiresSessionOwner|CatalogUsesInjectedSessionScope|ArtifactCatalogTransaction)$' -count=1
(cd web && npm test -- ../plugins/artifact/web/views ../plugins/artifact/web/lib/api/clients)
```
