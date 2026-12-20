# 功能级插件

构建选择由仓库根的 `plugins.yaml` 决定。默认清单启用全部内置插件。`plugins.minimal.yaml` 保留核心构建和全部编码工具，关闭 `@ 引用` 和工作区改动。自定义清单的 `plugins` 按登记顺序填写，`codingTools` 可选。省略 `codingTools` 选全部；填写时使用 `codingtools/` 中的描述符 ID。已知工具的旧记录仍能显示，所有既有凭据键继续参与脱敏。

## 目录模板

```text
plugins/example/
  plugin.yaml
  README.md
  server/
    go.mod
    module.go
  web/
    index.ts
```

```yaml
name: example
version: 1.0.0
description: Describe the feature and its purpose.
coreModules: [reference]
provides: [reference-sources]
server: true
web: true
```

模板中的模块名和扩展点名替换为 `server/modules/` 与 `server/architecture.json` 中由实现使用的条目。至少提供一个运行于服务端或前端的入口。服务端的内置 Go 模块用 `github.com/cocofhu/grasp/plugins/example` 作为导入路径。根 `server/go.mod` 使用相对 `replace` 指向 `plugins/example/server`。服务端入口导出 `Plugin() plugin.Plugin`；前端入口导出 `register(registry: FeatureRegistry)`。README 记录用途、配置和从核心获得的权限。

## 服务端插件契约

服务端插件实现 `server/internal/plugin` 的 `Plugin`：`Name()` 与目录名和清单条目一致，`Register(*plugin.Host)` 登记插件的贡献。`gen-plugins` 按清单顺序生成插件列表，组合根用 `plugin.Load` 装配一个 `Host`，在开始接收请求前调用 `Start`，停机时按相反顺序调用 `Stop`。

插件通过扩展点在定义包中声明的 `plugin.Slot` 提供实现，例如 `@ 引用` 用 `refapi.Implementation.Provide(host, factory)`。槽按 Go 值区分而非字符串键，插件、扩展点和组合根都导入同一个定义包，依赖关系对静态检查可见。同一个槽只允许一个插件提供，重复提供时启动失败。需要随服务启停的工作通过 `Host.OnStart` 与 `Host.OnStop` 登记。

组合根为每种贡献只构造一个实例。`@ 引用` 的五类来源都只读核心能力槽，组合根用 `refapi.Bind` 构造一次，再注入会话和会话历史。测试用 `plugintest.UseReferences` 按同样方式装配：Conversation 服务提供 GitHub 能力和会话摘要，会话历史服务提供被引用会话的读取，没有传入的部分以不可用的替身代替。

### 路由

插件用 `Host.Handle(method, path, handler)` 登记 HTTP 处理器，处理器是标准库的 `http.Handler`，路径参数用 `Request.PathValue` 读取。路由有两种：

- 认领核心路由：路径与核心在 `server/internal/router` 中注册的路由一致，且属于插件实现的模块（见 `server/modules/<模块>.json` 的 `routes`）。核心在原位置注册它，保留路径、方法、中间件和注册顺序，先运行自己的处理器完成鉴权和作用域解析，再用 `plugin.WithClaim` 把结果和错误输出方式交给插件；插件用 `plugin.ClaimFrom[T]` 读取。`@ 引用` 的 3 条 `references/search` 路由即如此，`T` 为 `refapi.Scope`。
- 新路由：放在 `/api/plugins/<插件名>/` 下，挂在 `/api` 分组上，沿用登录校验。新路由同样要在所属模块的 `server/modules/<模块>.json` 中登记、在 `server/openapi/paths/<模块>.yaml` 中登记操作。

其他路径会让服务启动失败。插件未被选中时，核心不注册它认领的路由；路由契约测试据此检查，只由插件实现的模块（核心中只有 `api` 包）在未选中插件的构建中没有路由。

### 启动顺序

组合根先创建核心服务，再填入能力槽并加载插件，然后按插件选择完成装配（例如工作区改动的轮次快照），最后才启动引擎调度器。这样插件在 `Register` 中就能拿到所有能力，任何回合开始执行前装配都已完成。新增能力槽时，提供它的服务需要在插件加载前创建。

## 核心能力目录

插件需要的核心能力由各模块在自己的 `api` 包中声明为 `plugin.Slot`，组合根在加载插件前用 `plugin.NewHost()` 建立插座板并填入，插件在 `Register` 中用 `Get` 取用。所有插件共用这一份目录，新增来源只需改插件；插件需要的能力还没有对应的槽时，才需要在核心模块的 `api` 包中新增。

| 槽 | 所属模块 | 提供的能力 |
| --- | --- | --- |
| `artifactapi.References` | `artifact` | 搜索可引用的产物、读取产物记录、检查版本是否存在、打开某个版本的文件 |
| `hostingapi.GitHubReferenceCapability` | `platform` | 共用的 GitHub 引用客户端（搜索、精确查找 Issue、PR、Discussion），以及会话仓库在沙箱中会使用的凭据 |
| `conversationapi.References` | `conversation` | 按用户搜索可引用的会话、读取引用目标、读取固定快照的锚点和消息数 |
| `conversationapi.ReferenceHistory` | `conversation` | 渲染固定会话的用户需求摘要，读取被引用会话的对话（由 Conversation 服务与会话历史共同提供） |

核心模块也可以在 `api` 包中声明由插件提供、组合根读取的功能开关。`changesapi.Feature` 由工作区改动插件提供：组合根只在该槽有值时开启轮次快照和查看接口，表和捕获规则仍归 `changes` 模块。插件名可以与模块名不同，`workspace-changes` 插件与 `changes` 模块即如此，模块说明继续放在核心目录。

插件使用某个槽，就要把所属模块写进 `plugin.yaml` 的 `coreModules`。组合根没有提供插件需要的槽时，插件应在 `Register` 中返回错误，让启动失败，而不是在请求时才报错。扩展点的提供者（如 `source/*`）仍只依赖扩展点定义和平台层，取数据的逻辑放在插件的主包中。测试用 `plugintest.Host(t, db)` 按组合根的方式填入这些槽。

## 插件可依赖的核心接口

编译进来的插件与服务端进程权限相同，能接触凭据和沙箱。archguard 按 `plugin.yaml` 的声明检查服务端插件的导入，审阅时只需对照声明，就能看出插件会用到哪些核心能力：

| 可以导入 | 条件 |
| --- | --- |
| 插件契约 `internal/plugin`（含 `Host.Handle` 与 `Claim`）、API 错误 `internal/apperr`、语言标签 `internal/lang`、文案目录 `internal/prompts`、会话线上类型 `internal/conversationwire` | 所有插件都可以 |
| 某个核心模块的 `api` 包 | 该模块写在 `coreModules` 中 |
| 某个扩展点的定义包 | 该扩展点写在 `provides` 中 |

其他核心包，包括 `internal/models`、各模块的实现包和其他平台包，插件都不能导入。`coreModules` 中的每个模块都必须实际被导入，没用到的声明会被拦下。插件之间不能互相导入。

## 稳定性承诺

上表中可以导入的包，以及 `plugin.yaml` 和 `plugins.yaml` 的格式，构成插件的公开接口。第一阶段只承诺两点：

1. 修改公开接口时，在 `CHANGELOG.md` 的 `Unreleased` 中单列一条 “Plugin API” 说明，写明受影响的包和迁移方式，并在同一个 PR 中更新所有内置插件。
2. 删除或改变公开接口中的导出标识符之前，先用 `// Deprecated:` 注释标记，并至少保留一个小版本。

仓库外的插件和带版本号的插件 API 属于 #1492 的第二阶段，本承诺不覆盖它们。

## 前端插件接口

前端入口在 `register(registry)` 中登记贡献。插件只能导入 `web/src/plugins/api` 和 `web/src/components/ui`，其余核心代码由 lint 拦下。

| 接口 | 用途 |
| --- | --- |
| `registry.registerReference(feature)` | 提供 `@ 引用` 的选择器、标签和来源 |
| `registry.registerConversationWidget(placement, widget)` | 在对话工具栏（`toolbar`）或输入框上方（`composer`）加入组件。`surfaces` 选择出现的界面，`order` 决定与核心按钮的先后，`bindings(context)` 从宿主上下文生成组件属性，返回 `undefined` 时不显示 |
| `ConversationWidgetContext` | 宿主通过 `surface` 指定会话界面，通过 `workspace.target` 传入会话 ID 和可选的轮次 ID |
| `featureHttp.request` | 带核心凭据与错误处理的 API 请求 |
| `renderMarkdown`、`codeHighlighter` | 核心的 Markdown 渲染和代码高亮，插件共用同一份依赖 |
| `ApiSchemas` | `server/openapi/components.yaml` 生成的数据结构类型 |

引用组件的宿主在 `web/src/components/conversation/`，交互实现在 `plugins/reference/web/`。宿主通过插件注册表选择组件。

| 宿主 | 插件实现 | 关闭引用插件时 |
| --- | --- | --- |
| `ReferencePickerHost.vue` | `ReferencePicker.vue` | 不显示选择器 |
| `ReferenceChipHost.vue` | `ReferenceChip.vue` | 保留消息中的 `@标签` 文字 |
| `ComposerReferenceChipsHost.vue` | `ComposerReferenceChips.vue` | 保留默认插槽中的输入框 |

插件目录没有自己的 `package.json`，需要的第三方库由核心通过 `web/src/plugins/api` 转出。插件的前端单测放在插件自己的 `web/` 目录中，以 `.test.ts` 结尾，随前端测试一起运行。

## 核心与插件的分工

插件使用声明的核心 `api` 及前端的 `web/src/plugins/api` 和通用 UI。核心只在生成注册文件导入插件。插件扩展数据操作沿用所属模块的契约，持久化表继续归核心所有者。插件 Go 源码沿用核心的枚举、国际化、API 错误和 lint 检查。新能力需要一个清晰的注册入口及其契约测试。

## 生成与构建

命令从仓库根执行，生成文件随默认清单入库。CI 在该清单下检查漂移。

```bash
(cd server && go run ./cmd/gen-plugins && go run ./cmd/gen-codingtools)
(cd server && go run ./cmd/gen-plugins -check && go run ./cmd/gen-codingtools -check)
```

定制构建可用独立检出目录。设定 `GRASP_PLUGINS` 后重新生成两端的登记与工具清单，再从该目录构建。Docker 使用同名构建参数。

```bash
export GRASP_PLUGINS=plugins.minimal.yaml
(cd server && go run ./cmd/gen-plugins && go run ./cmd/gen-codingtools && go build ./cmd/server)
(cd web && npm run build)
docker build -f server/Dockerfile --build-arg GRASP_PLUGINS=plugins.minimal.yaml .
```

CI 的最小构建运行全部服务端测试，检查 Go 服务端依赖和前端产物的源码来源。依赖某个插件的服务端测试在开头调用 `plugintest.Requires(t, "<插件名>")`，在未选中该插件的构建中跳过并说明原因。前端在最小构建下运行类型检查、构建和全部单测；依赖插件的用例用 `web/src/test/plugins.ts` 中的 `withoutReference`、`withoutWorkspaceChanges` 写成 `it.skipIf(...)`，在未选中对应插件的构建中跳过。最小构建另跑 `npm run test:e2e:minimal`：登录、项目、会话与产物的 Playwright 冒烟用例；需要插件的端到端用例用 `e2e/helpers/plugins.ts` 的 `withoutReference` 写成 `test.skip(...)`。默认构建保留功能契约、已有端到端用例和界面测试。 [引用插件示例](../../plugins/reference/README.md) · [工作区改动插件示例](../../plugins/workspace-changes/README.md)
