# @ 引用

引用插件为会话、新建会话页面和预览抽屉提供候选搜索、输入中的标签和引用读取。会话、代码托管与产物来源分别登记，GitHub Issue 与 PR 共用搜索通道。

服务端的引用调度由 [module.go](module.go) 提供，前端选择器和标签由 [web/](web/) 提供。数据读取复用核心的会话范围、仓库权限、凭据及产物版本检查，记录由原模块保存。

## 来源如何装配

[插件清单](plugin.yaml) 声明可用来源。[生成代码](../../cmd/grasp/plugins_gen.go) 按产品中的 `parts.reference` 顺序给每个来源的 `Install` 传入各自的 `Inputs`，把结果汇总为 `Inputs.Sources`。[Register](plugin.go) 通过 `Outputs.Search` 向 [HTTP 路由](routes/routes.go) 提供候选查询，通过 `Outputs.Reader` 向下载路由和 [MCP 工具](tools/tools.go) 提供已附加引用的读取能力。Agent Loop 的 [Bindings.References](../agent-loop/execution/api/bindings.go) 接收 `Outputs.References`，负责准备、固定和展示引用。未启用插件时，普通会话使用[缺省实现](../conversation/records/api/chatref/reference_service.go)。[共享搜索通道](api/registry.go) 使用最先登记的来源执行搜索，调整顺序会改变搜索行为。

`full` 和 `headless` 包含会话、GitHub 和产物来源，其中 `headless` 不提供浏览器页面。`development` 只保留会话和产物来源。`minimal` 移除整个引用插件。

会话仅暴露授权范围和引用读写契约。注册表、查找、去重和实际来源都由插件装配。

- [会话来源](parts/conversation/actions.go)通过 `conversationapi.ReferenceIndex` 搜索和固定会话，通过 `conversationapi.ReferenceReader` 渲染摘要并读取被引用的对话。
- [GitHub 来源](parts/github/actions.go)按安装创建查询客户端，使用 Code Hosting 的 `Outputs.GitHub` 提供的 API 地址，安装该来源时才从 `hostingapi.RepositoryAccess` 绑定 GitHub 选择器。每次请求按当前仓库范围选择凭据。
- [产物来源](parts/artifact/actions.go)通过 `attachments.ReferenceAccess` 读取[产物插件](../artifact/README.md)提供的版本和文件。

共享项目的首页和会话内使用同一套会话候选。服务端核验项目执行权限后，按项目所有者和项目 ID 搜索标题，包括该项目中原有的个人会话。发送和固定历史时复用同一范围。个人会话仍可搜索本人的会话。GitHub 候选继续按仓库查询，产物候选仍按原会话可见性过滤。

首次发送共享聊天时，首页和侧聊会把草稿中的会话 ID 作为重复的 `targets` 参数传给发起前查询。服务端按同一范围批量筛选，最多查 5 个。粘贴内容和恢复的草稿同样经过检查，找不到的会话会在创建工作区或聊天前提示重选。历史标签是否允许跳转取决于查看者能否直接打开原会话，成员仍可拖动旧个人会话的标签再次引用。

每次调用 `read_reference` 或下载时都校验工具授权和会话令牌。[历史查询](../agent-loop/history/internal/app/history.go) 在当前上下文的用户消息中按引用 ID 查找记录。插件按记录中的来源分派，读取时复核目标权限。仅选入产物来源时挂载下载路由。产物在准备时固定版本，摘录与分段下载共用该版本，请求参数无法改选新版。

每个来源可以在一条 `api.Contribution.Help` 中提供双语说明，按安装顺序加入 `read_reference`。编译时移除 Reference 会同时移除路由、工具、来源与前端组件。

新增来源时在 `parts/<名称>/` 返回服务端贡献，在 `web/parts/<名称>.ts` 导出 `sources` 列表，随后在插件和选用的构建清单中登记。参见[引用来源契约](api/SEAM.md)和[插件开发指南](../../docs/dev/feature-plugins.md)。

## 增加通用文本来源

已经内置的会话、GitHub 和产物来源有各自的字段。只需要标题、目标和可选副标题的新来源可使用通用候选。按以下步骤添加一个命名为 `guide` 的来源。

1. 在 `parts/guide` 定义 `type Inputs struct{}` 并提供 `func Install(Inputs) ([]api.Contribution, error)`。为新来源定义作用域内唯一的目标键。用相同标识 `x_guide` 登记种类和搜索通道。搜索时用传入的授权范围筛选，在准备和读取时重新校验授权，禁止信任客户端提供的标题、版本或地址。
2. 候选包含 `kind`、`target`、`title`，可选 `subtitle`。客户端只提交 `kind` 与 `target`。来源负责解析目标、生成展示信息、固定版本并按版本读取。使用已有 `read_reference` 工具及其授权。
3. 在 `web/parts/guide.ts` 导出来源列表。`kind`、`lane` 和 `tab` 使用同一个满足 `^x_[a-z][a-z0-9_]*$` 的标识。提供本地化 `tabLabel`、键、标题、图标和跳转函数。没有安全的跳转目标时让 `href` 返回空字符串。按可用范围声明 `workspace`。
4. 在本插件的 `plugin.yaml` 和所需产品的 `parts.reference` 清单中加入 `guide`，重新生成并构建。使用其他来源时替换来源名称和标识。

## 选择器与浏览器契约

[浏览器入口](web/plugin.ts) 接收生成器按产品挑选的[来源列表](web/parts/)，向注册表提供[搜索客户端](web/contracts/client.ts)、候选选择器、历史标签和编辑器标签。嵌入抽屉用自己的会话请求函数创建查询客户端。每个来源按 [ReferenceSource](../../web/src/plugins/api/reference.ts) 声明类型、通道、标题和链接。选入[产物来源](web/parts/artifact.ts)时必须同时提供 `artifact.preview`。[会话输入](../conversation/web/contracts/useReferenceComposer.ts) 对已移除的来源保留纯文本，避免重新提交无效的结构化引用。

[搜索接口](openapi/paths/reference.yaml) 覆盖会话内、发起前和嵌入场景。[MCP 引用读取](openapi/paths/artifact.yaml) 沿用 `artifact` 标签，路径归 Reference 所有。[浏览器词典](locales/) 提供选择器、工具授权和错误文案，[服务端消息](messages/) 提供引用内容与提示。

## 边界与评审

来源负责候选查询和固定引用，原始数据的所有者负责授权与读取规则。分别验证只选会话来源、添加产物来源和关闭整个插件。检查所选类型、选择器、专属下载路径与 OpenAPI 一致，区分共享搜索入口和仅适用于某一来源的操作。

## 验证

前端测试使用 [Web 工程](../web/README.md) 的依赖，首次运行前在仓库根目录执行 `npm --prefix web ci`。

在仓库根目录运行来源注册的契约测试。

```bash
go test ./plugins/reference ./internal/plugintest ./plugins/http/handlers -run '^(TestSourceContributedThroughConstructor|TestCompiledReferenceSources|TestPinnedArtifactDownload)$' -count=1
python3 scripts/build-profile.py github-only-reference --output "$(mktemp -d)/github" --verify
(cd web && npm test -- ../plugins/conversation/web/contracts/useReferenceComposer.test.ts ../plugins/conversation/web/contracts/referenceTokens.test.ts)
```

可运行的最小示例位于 [testdata/guide](testdata/guide/)。执行 `cd web && npm ci` 后，回到仓库根执行 `python3 scripts/check-reference-source.py`。脚本在独立目录加入示例，用真实 Go 搜索结果测试选择器和引用标签，随后物理删除示例并验证未再编入或发出请求。示例只读取固定公开文本，不示范第三方鉴权。四种发布配置都不包含示例。
