# 产物版本与文件交付

[Artifact](plugin.yaml) 把会话生成的文件保存为可查阅和下载的版本，支持通过 MCP 把指定版本发送到回复中。`full`、`headless` 和 `development` 包含该插件，`minimal` 移除它的路由、工具和表注册。

[路由](routes/routes.go)和 [MCP 宿主](../mcp/plugin.go)通过 `artifact.service` 绑定同一份产物服务。宿主校验会话与权限后，[工具](tools/tools.go)从 [ArtifactAccess](../mcp/api/artifacts.go) 取得本次调用的存储、文件交付和预览能力。[产物读写](tools/actions.go)、[文件发送](tools/files.go)和[本地诊断会话](httpapi/doctor.go)随插件一起装配和裁剪。

## 注册时有哪些输入和输出

[生成的装配代码](../../cmd/grasp/plugins_gen.go) 从 [Storage](../storage/plugin.go) 取得数据库和文件大小上限，从 [Conversation](../conversation/plugin.go) 取得会话锁。[plugin.go](plugin.go) 在 `Inputs` 中声明这些依赖。数据库按类型匹配，大小和锁分别通过 `storage.max-file-bytes` 和 `conversation.lock-session` 匹配。`Register` 检查数据库和锁，构造一次服务，返回以下三个 `Outputs` 字段。

| 输出 | 谁使用 |
| --- | --- |
| `Outputs.Service` | MCP 与 HTTP 共用同一服务。目录、嵌入页与诊断会话都从 HTTP 绑定读取，重复构造路由沿用同一 MCP 宿主的诊断会话。 |
| [Outputs.References](../conversation/records/api/attachments/references.go) | Reference 的[产物来源](../reference/parts/artifact/actions.go)用它搜索、固定版本并读取文件 |
| [Outputs.Provider](../conversation/records/api/attachments/plugin.go) | 插件通过[工作区绑定](workspace.go)解析来源文件和固定预览，宿主提供授权后的会话、目录与文件读取能力 |

## 追踪文件版本

- 同一产物在不同版本间保留 ID。HTTP 查询历史版本先核对用户归属，MCP 投递先按 ID 查会话。两者都只打开目标版本，当前文件缺失时仍可访问完好的历史版本。保存和打开指定版本见[版本服务](internal/app/file_revisions.go)。
- 写入、读取和固定预览按完整名称匹配，保留首尾空格，拒绝全空白名称。[会话 ZIP 导出](httpapi/artifact_pack.go)在整理路径后分配唯一文件名，避免目录被移除或使用默认文件名时发生覆盖。
- [交付事务](internal/delivery/file_delivery.go) 负责将交付回执和原回复的附件一起写入。排查重复发送时，同时核对会话、版本和回执。
- 下载和预览的 HTTP 入口在 [routes](routes/)，工具绑定在 [tools](tools/tools.go)。数据归属和约束见 [存储约束](internal/MODULE.md)和[投递事务](internal/delivery/MODULE.md)。

## 产物页和会话面板

[浏览器入口](web/plugin.ts) 登记 `/artifacts`、`/embed/sessions/:sessionId/artifacts` 和设置菜单，向 `conversation.panel` 插槽贡献 `artifact.panel`，并提供 `artifact.preview`。[功能实现](web/feature.ts) 按需加载预览、附件和面板组件。会话侧通过[公开接口](../../web/src/plugins/api/artifact.ts)取得能力，插件从 [Conversation 的公开接口](../conversation/web/contracts/artifact-host.ts)取得预览容器和抽屉支持。

[请求客户端](web/lib/api/clients/artifactsClient.ts) 与[版本、下载及嵌入契约](openapi/paths/)一起维护。页面、导航和错误文案在 [locales](locales/)，服务端消息在 [messages](messages/)。移除插件时同时移除 `parts.reference` 中的 `artifact`。可参考[保留会话引用的裁剪清单](../../cmd/gen-plugins/testdata/web-without-artifact-with-reference.yaml)。裁剪后仍可打开基础资源预览。

## 边界与评审

文件版本和交付规则由 Artifact 决定，Conversation 维护消息中的引用，Reference 提供候选选择。验证同名文件再次写入后，旧消息仍能定位原版本。移除 Artifact 时，同时检查工具列表、上传脚本和仅用于产物的来源入口。

## 验证

前端测试使用 [Web 工程](../web/README.md) 的依赖，首次运行前在仓库根目录执行 `npm --prefix web ci`。

在仓库根目录验证缺少必要输入时注册失败，提供数据库和会话锁后两组能力都可用。

```bash
go test ./plugins/artifact -run '^TestProviderRequiresSessionOwner$' -count=1
(cd web && npm test -- ../plugins/artifact/web/views ../plugins/artifact/web/lib/api/clients)
```
