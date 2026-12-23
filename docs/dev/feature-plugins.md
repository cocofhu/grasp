# Grasp 编译期插件开发指南

业务能力在构建时选定。每份产品由一个 Go 程序、接口文档、编译清单和按需生成的 Web 静态文件组成。运行时按生成的 Go 调用顺序组装依赖，无需扫描目录或下载代码。所有插件与服务进程共享权限，部署前需要审查源码。部署与故障演练见[运维指南](../../deploy/README.md)。

## 从目录找代码

```text
go.mod                            Grasp 服务、插件和构建工具
kernel/
  i18n/                           语言选择和独立词典渲染
  errors/                         通用错误、错误分类和响应协议
  config/                         读取环境变量与解析时长
  registry/                       类型槽、注册表、冲突检查与冻结
  lifecycle/                      顺序启动、失败回滚与逆序释放
  scope/                          取消、等待和停止接收后台工作
cmd/
  gen-plugins/                    读构建清单，产生装配代码及发布清单
  grasp/                          进程入口、运维命令、跨域编排与生成的构造调用
profiles/                         full、headless、development、minimal
deploy/                           运行配置与故障演练说明
plugins/<name>/                   plugin.go、plugin.yaml、architecture.json、README.md 与测试
  api/ 或 <模块>/api/             按需公开的领域接口和数据类型
  settings/                       插件管理的部署配置与说明
  messages/                       自有的中英文模板与键名
  errors.yaml                     公开的 API 错误码和分类
  locales/                        插件自有的 Web 中英文文案
  internal/                       仅在 Go 允许的父目录范围内使用的实现
internal/                         构建清单、工程检查和测试辅助
architecture.json                 全局分层、共享包、跨模块事务及扩展点
web/                              前端应用、公共组件和测试
sandbox-gateway/                  独立发布的 Runner、Runtime 和连接协议
```

业务实现、数据模型、文案和接口放在负责它们的插件中。跨插件复用时，由所有者在 `plugin.yaml` 的 `public` 中列出可导入的子包。例如[工作区快照](../../plugins/projects/workspaces/api/worktree/snapshots.go)归 Projects，[附件契约](../../plugins/conversation/records/api/attachments/service.go)归 Conversation。仓库根目录的 [internal](../../internal/) 仅供构建、检查和测试使用。宿主在 [cmd/grasp](../../cmd/grasp/) 读取部署配置、设置日志并汇总表注册。`go list -deps ./cmd/grasp` 的结果不得包含根目录 `internal/`。

`plugin.yaml` 描述可编译的功能和构造依赖。插件目录下的 `architecture.json` 记录模块职责、允许的依赖和 HTTP 路由前缀，供开发检查和覆盖率统计使用。

模块的 `dir` 相对当前清单目录解析，子包归最近的模块。只有归属不同的包才需要写入 `packages`，例外仅对该包生效。比如 `plugins/conversation/queue` 下新增的存储子包自动归入 `turnqueue`。各表的归属取自插件注册的 Schema，检查时还会核对模型定义所在的包。裁剪构建只装配入选插件，仓库级检查仍覆盖全部模块。

## 插件目录

每个含 `plugin.yaml` 的插件根目录都要有 `plugin.go` 和链接到它的 `README.md`，与清单和代码一起维护。说明插件的职责和启用范围、依赖从哪里来、提供哪些能力、配置或启停时要注意什么，并给出从仓库根目录可运行的验证命令。详细的表归属、模块边界和扩展契约可链接到相应的 `MODULE.md` 或 `SEAM.md`。

| 插件 README | 从这里查什么 |
| --- | --- |
| [storage](../../plugins/storage/README.md) | 数据库连接池、初始化、消息负载、附件和恢复点 |
| [code-hosting](../../plugins/code-hosting/README.md) | GitHub 和 GitLab 仓库地址、凭据范围及 GitHub 引用客户端 |
| [identity](../../plugins/identity/README.md) | 安装标识、账户权限、审计、用量和分享 |
| [agent](../../plugins/agent/README.md) | Agent 目录、凭据、模型绑定与工具授权 |
| [projects](../../plugins/projects/README.md) | 仓库、项目、多仓工作区与独立快照 |
| [sandbox](../../plugins/sandbox/README.md) | 共享沙箱、网关、运行时和恢复 |
| [conversation](../../plugins/conversation/README.md) | 会话、消息、队列、租约、回执和事件 |
| [redis](../../plugins/redis/README.md) | 可选的跨节点通知与轮询 |
| [agent-loop](../../plugins/agent-loop/README.md) | 轮次执行、任务交接、预览与浏览器 |
| [artifact](../../plugins/artifact/README.md) | 产物版本、文件交付和读写接口 |
| [reference](../../plugins/reference/README.md) | 引用搜索、来源注册和前端组件 |
| [workspace-changes](../../plugins/workspace-changes/README.md) | 改动捕获、快照查询和归档回收 |
| [preview-expose](../../plugins/preview-expose/README.md) | Runner 预览域名策略及 HTTP 和 MCP 共用的地址选择器 |
| [page-harness](../../plugins/page-harness/README.md) | HTML 预览中的元素选取、聊天抽屉和同源脚本 |
| [http](../../plugins/http/README.md) | HTTP 路由、中间件与 WebSocket |
| [mcp](../../plugins/mcp/README.md) | 会话授权、工具发现与调用 |
| [web](../../plugins/web/README.md) | 浏览器入口、静态文件与前端路由 |

## 选定产品

| Profile | 插件数 | MCP 工具绑定 | Web | 引用来源 | 工作区改动 | Redis 支持 |
| --- | ---: | ---: | --- | --- | --- | --- |
| full | 17 | 15 | 有 | 会话、产物、GitHub | 有 | 可选 |
| headless | 16 | 15 | 无 | 会话、产物、GitHub | 有 | 可选 |
| development | 16 | 15 | 有 | 会话、产物 | 有 | 无 |
| minimal | 12 | 6 | 无 | 无 | 无 | 无 |

四个产品默认包含 [Page Harness](../../plugins/page-harness/README.md)，它与 Web 可以独立裁剪。[无工具栏的测试清单](../../cmd/gen-plugins/testdata/without-page-harness.yaml) 保留 Web 和预览代理。生成器同步更新路由、产品 OpenAPI 和 `web/src/plugins/selection.generated.ts`。前端按同一选择决定是否发布脚本和申请聊天抽屉票据。

四个产品都使用 Code Hosting 的仓库凭据规则。只有 `full` 和 `headless` 选择了 `parts.reference` 中的 `github`，可以在会话里引用 GitHub 条目。

表中是可绑定工具数。用户最终可见的列表还要通过会话授权、工具用途与当前资源的检查。minimal 保留任务执行、项目、沙箱、HTTP、MCP 和交接，移除产物与引用等可选实现。编码工具的选择独立使用 `codingTools`，省略时选择全部。

```bash
# 在仓库根生成和检查默认产品
go run ./cmd/gen-plugins
go run ./cmd/gen-codingtools
go run ./cmd/gen-plugins -check
go run ./cmd/gen-codingtools -check

# 在空的输出位置生成一份独立产品
python3 scripts/build-profile.py minimal --output /tmp/grasp-minimal --verify --smoke
```

发布脚本只复制 Git 已跟踪的文件。新增文件应先加入索引。每次构建使用私有工作目录，先生成代码并核对路由、声明和授权，再物理删除未选择的插件及来源，检查 `go list -deps` 并重新构建和测试。带 Web 的冒烟测试需要在仓库的 `web` 安装 Playwright 及 Chromium。输出含 `grasp`、`profile.json`、`openapi.json`、`packages.txt`，带 Web 的产品还含 `web/dist`。清单记录文件 SHA-256 和产品契约标识。

## 依赖怎样进入二进制

1. `internal/buildmanifest` 严格读取 `profiles/*.yaml` 与每个入选目录的 `plugin.yaml`。同一能力只能有一个提供者。同名工具、相同方法和路径形状的路由、重复表提供者均会中止生成。
2. 对所有必需依赖、选中的可选依赖和直接导入做拓扑排序。缺失依赖或出现循环时报告依赖路径。没有相互依赖的项遵循清单顺序。
3. 所有入选的服务端插件都在根目录 `plugin.go` 声明 `Inputs`、`Outputs` 和 `Register`。插件只声明外部依赖和对外发布的能力，包内的构造函数由插件自己调用。
4. 生成器按类型或 `cap` 名称连接输入和输出，合并字段依赖与清单依赖排序，生成显式的 Go 调用。可选能力缺席时注入 `nil`。
5. [生成器](../../cmd/gen-plugins/schema.go) 按插件名、版本、所选部件、路由、扩展点、MCP 工具和编码工具计算产品标识。用目标产品的 `grasp init` 初始化空库。节点启动时核验产品标识和实际表结构。

| 清单项 | 用法 |
| --- | --- |
| `exports` / `requires` | 发布命名能力并声明产品必须包含哪些能力。实际传参由 Go 字段决定。 |
| `optional` | 声明可选的构造依赖。提供者入选时参与排序。Go 输入能否缺省由字段的 `optional:"true"` 决定。 |
| `imports` / `public` | 跨插件导入要求目标子包列入对方的 `public`。若已在 `requires` 声明目标插件，无需重复写入 `imports`。仅导入时用 `imports`，参与排序但不增加构造参数。 |
| `service` / `inputs` / `ownsResources` | 分别表示基础服务、需要宿主提供本包的 `Options`、需要登记已取得资源的释放函数。 |
| `extension` / `parts` | 加载功能入口及选定来源。Go 和 Web 由同一选择产生。 |
| `schemas` / `seeds` | 由数据所有者提供模型与首次初始化函数。Storage 按驱动执行建库并校验快照。 |
| `tools` / `routes` / `mount` | 生成工具、授权清单和 HTTP 挂载表。对应的路由实现、说明和测试随插件维护。 |
| `shared` | 按包名列出生产代码额外使用的平台包。`kernel/registry`、`kernel/errors`、`kernel/i18n` 可直接使用。 |
| `provides` | 声明插件实现的扩展点，由全局清单核对提供者。 |

若仅为使用具体类型而形成导入环，可由消费方定义窄接口，双方用相同的 `cap` 名称连接。构造时相互依赖仍会被拒绝。需要共享的数据类型放在所属插件的公开包，例如 MCP 的[预览端口](../../plugins/mcp/api/preview/port.go)。生成器汇总各插件的工具绑定。

## 从一个字段追到提供方

以引用会话里的产物为例。开发者可以沿着下面的顺序，从消费方查到数据访问权限由谁提供。

1. [产物来源](../../plugins/reference/parts/artifact/actions.go) 在 `Inputs.Artifacts` 请求 [`attachments.ReferenceAccess`](../../plugins/conversation/records/api/attachments/references.go)，包含搜索、版本查询和读取能力。
2. [产物插件](../../plugins/artifact/plugin.go) 的 `Outputs.References` 声明同一接口。它在 `Register` 中用共享数据库和会话锁构造服务，返回供引用使用的读取接口和供宿主使用的交付能力。
3. [生成器](../../cmd/gen-plugins/features.go) 用 `go/packages` 读取入选的服务、功能入口和部件。AST 定位 `plugin.go` 顶层声明，`go/types` 比较字段和函数签名。生成器按匹配关系把产物插件排在引用插件之前。
4. [生产装配](../../cmd/grasp/plugins_gen.go) 将前一步的 `References` 直接赋给来源的 `Artifacts`。各来源的 `Install(Inputs) ([]api.Contribution, error)` 按产品中的 `parts.reference` 顺序执行，结果汇入 [Reference 的 Inputs.Sources](../../plugins/reference/plugin.go)。[测试装配](../../internal/plugintest/registry_gen.go) 使用相同的生成逻辑。

因此，新增插件若只用已有能力和扩展点，改动范围是插件目录、产品选择和生成文件。引入新的宿主行为时，还要给它提供消费位置。

### 怎样声明统一入口

在 `plugin.yaml` 启用 `server: true`。插件根目录的 `plugin.go` 必须同时声明 `Inputs`、`Outputs` 和顶层函数 `func Register(env registry.Env, in Inputs) (Outputs, error)`。两个结构体都由插件自己定义，没有相应字段时使用空结构体。插件内部对象由普通 Go 代码创建。

[工作区改动](../../plugins/workspace-changes/plugin.go) 声明了四项输入和一项输出。

```go
type Inputs struct {
    DB        *gorm.DB
    MaxBytes  int64                                             `cap:"storage.max-file-bytes"`
    LockSpace func(*gorm.DB, string) error                      `cap:"projects.lock-space"`
    Members   func(*gorm.DB, string) ([]changesapi.Repo, error) `cap:"projects.members"`
}

type Outputs struct {
    Observers *capture.Hooks
}
```

| 声明 | 生成时怎样处理 |
| --- | --- |
| 普通导出字段 | 按 Go 类型身份匹配，支持类型别名，字段名可以不同。禁止嵌入字段。 |
| `cap:"名称"` | 只匹配同名输出，再检查提供方类型能否赋给输入。可区分多个相同类型的值，也可让两边独立声明窄接口。 |
| `optional:"true"` | 限指针或接口。缺少提供者时传 `nil`，重复提供或同名类型不兼容仍会报错。 |
| `parts:"true"` | 每个功能入口至多声明一个这样的切片，收集产品选中的有序部件。 |
| `Outputs` | 只发布列出的能力。注册失败会中止装配。指针、接口和函数输出会检查 `nil`。 |

[生成器](../../cmd/gen-plugins/bindings.go) 从 [Storage](../../plugins/storage/plugin.go) 的 `DB`、`MaxFileBytes` 和 [Projects](../../plugins/projects/plugin.go) 的 `LockSpace`、`Members` 直接填充这四个字段。`Members` 只返回已就绪的仓库。

插件之间用 `Inputs` 和 `Outputs` 传参。宿主若需要按产品选择接入功能，插件可在注册时调用 [`capture.Observers.Publish(env, hooks)`](../../plugins/projects/workspaces/api/changes/capture/capture.go) 发布到类型化插槽。[宿主](../../cmd/grasp/services.go) 在整批注册成功后用 `capture.Observers.Get` 检查该功能是否存在，再接入沙箱和会话。

### 同一个入口在什么时候执行

| 阶段 | 选择条件与完整产品的注册顺序 | 何时执行 |
| --- | --- | --- |
| 基础服务 | `service: true`。Storage、Code Hosting、Identity、Redis、Agent、Projects、Conversation | [openServices](../../cmd/grasp/services_gen.go) 逐个注册并启动。`grasp init` 到此为止，随后释放资源。 |
| 节点 | `server: true` 且未标记 `service` 或 `extension`。Preview Expose、MCP、Sandbox、Agent Loop、HTTP、Page Harness、Web | Runner 就绪后，[loadRuntime](../../cmd/grasp/plugins_gen.go) 注册节点插件。例如 Preview Expose 向 MCP 和 HTTP 提供同一地址选择器。 |
| 项目功能 | `extension: true`。Artifact、Reference、Workspace Changes | 项目和会话就绪后，[loadFeatures](../../cmd/grasp/plugins_gen.go) 注册功能插件及所选来源。例如会话来源使用 Conversation 的索引和 Agent Loop 的历史读取接口。 |

每个插件只在一个阶段注册。各阶段都能使用 [Bootstrap](../../cmd/grasp/config/bootstrap.go)、前面阶段及本阶段前序插件的输出。`Options` 只传给声明它的基础服务。缺少必需输入、重复提供、依赖成环或提前依赖后续阶段都会让生成失败。可选依赖一旦入选也要遵守阶段顺序。

[Redis](../../plugins/redis/plugin.go) 通过 `queue.wakeups` 提供通知接口。[Conversation](../../plugins/conversation/plugin.go) 声明同名的可选 `turnqueue.Wakeups`。完整产品在 Redis 构造成功后取一次输出，精简产品传 `nil`，不导入 Redis。队列始终以数据库为准。未编入 Redis 却设置 `GRASP_REDIS_URL` 会使服务启动报错。

### 配置从哪里来

- 必选插件在 `plugins/<name>/settings/` 定义部署配置的类型、默认值、环境变量和校验逻辑。[进程配置](../../cmd/grasp/config/sections.go) 汇总各插件的顶层配置段，环境变量优先于 YAML 文件，文件优先于默认值。`Bootstrap` 只共享 `Context`。其他字段用 `plugin:"名称"` 限定接收者，插件只取得所属配置、指定的值或读取本分区的函数。生成器会拒绝跨插件读取和从插件导入宿主配置。例如 [Preview Expose](../../plugins/preview-expose/plugin.go) 用启动快照生成策略，修改后重启生效。
- 可裁剪插件可以在 `Register` 中设置默认值，再用 [`env.DecodeConfig`](../../kernel/registry/feature.go) 严格读取 `plugins.<插件名>`，最后检查业务约束。插件未入选时无需加载该段。示例见[工作区改动的清理间隔](../../plugins/workspace-changes/README.md)。
- [配置文档生成器](../../cmd/gen-configdoc/options.go) 汇总 `cmd/grasp/config/options.json` 和各插件的 `settings/options.json`。修改配置说明后执行 `go run ./cmd/gen-configdoc -out docs/reference/CONFIGURATION.md`。

### 启动和关闭

- 基础服务由 [registry.Open](../../kernel/registry/service.go) 逐个注册和启动。数据库、账本和 Redis 连接需要在后续构造前就绪。取得资源就调用 `env.OnStop`，即使构造同时返回了错误也要登记。生成代码根据 `ownsResources` 核对成功路径。
- 节点和项目功能分别由 [`Host.Assemble`](../../kernel/registry/plugin.go) 批量注册。构造、部件安装和输出检查全部成功后才发布该批插槽。失败会丢弃待发布的值并禁止该注册表启动。
- 插件可多次调用 `env.OnStart` 登记启动操作。`Host.Start` 冻结注册表，按依赖顺序执行这些操作。启动函数返回本次获取资源对应的释放函数和错误。
- 部分启动失败时，同时返回释放函数和错误。[生命周期管理](../../kernel/lifecycle/lifecycle.go) 在异常退出时也会回收已登记的资源。普通启动失败先释放当前步骤，再逆序释放此前的步骤。注册失败时该批后台工作尚未开始。
- 正常退出依次关闭项目功能、节点插件和基础服务。数据库池和通知连接由创建者关闭。

新增或修改字段后在仓库根目录执行 `go run ./cmd/gen-plugins`，检查生成的赋值和顺序。`go run ./cmd/gen-plugins -check` 检查文件漂移。`go test ./cmd/gen-plugins ./internal/plugintest ./kernel/...` 验证依赖诊断、README、注册和释放。构建时还要检查裁剪后的产品。

## 增加能力

下面的清单展示最小的服务型插件。按需声明字段，避免添加空目录或空的启动与关闭函数。

```yaml
name: example
version: 1.0.0
description: Resolve project metadata.
server: true
service: true
exports: [example]
requires: [storage]
```

在 `plugins/example/plugin.go` 声明依赖和输出。下面的 `New` 由本包实现，`Storage` 只暴露实际使用的方法。

```go
type Storage interface{ Database() *gorm.DB }
type Inputs struct {
    Storage Storage `cap:"storage"`
}
type Outputs struct {
    Reader *Service `cap:"example.reader"`
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
    return Outputs{Reader: New(in.Storage.Database())}, nil
}
```

在同目录的 `README.md` 链接 `[Register](plugin.go)`，写清输入、输出、生命周期和验证命令。补齐 `architecture.json`，将插件加入目标产品。需要此服务的插件声明 `requires: [example]`，在 `Inputs` 中用 `cap:"example.reader"` 请求 `*Service` 实现的接口。验证完整构建及裁剪后的构建。

- 新增引用来源时，在 `plugins/reference/parts/<名称>` 导出 `Install`，在 `plugins/reference/web/parts/<名称>.ts` 导出 `sources`。把名称加入插件声明和目标 Profile。共享搜索通道需要约定唯一的搜索实现。细节见[来源契约](../../plugins/reference/api/SEAM.md)。
- 新增文案或 API 错误码时，更新插件自己的 `messages/`、`errors.yaml` 和 `locales/`。参见[错误分层与国际化](agent-i18n.md)。运行 `go run ./cmd/gen-errcodes` 后，核对插件 `api/errcodes`、根包导入和 Web 清单。
- 新增 HTTP 接口时，由插件的 `routes.Mount` 选择经过鉴权的分组。通过窄接口获取授权主体和作用域，服务层再次检查会话或项目所有者。声明方法和路径，补齐 `plugins/<name>/openapi/paths/<module>.yaml` 和归属清单。生成的 `plugins/http/router/mounts_gen.go` 只导入被选择的路由。
- 新增 MCP 工具时，在 `tools.Bind` 返回声明和实现。工具绑定、授权候选和前端分组分别生成在 `plugins/mcp/host`、`plugins/agent/api/grants` 与 `web/src/plugins`。覆盖列表和直接调用两个入口，特别检查无权限与会话成员撤销。创建工作区与交接须显式授权。
- 新增数据表时，更新所属插件的 `schema.Tables`、模块清单、三种数据库的结构快照及 `cmd/grasp/serverschema` 测试。在同一个事务中传递 `database.WithTx` 上下文。新建第二个数据库池会破坏租户和事务边界。

### 验证一个新引用来源

在 `plugins/reference/testdata/guide` 放置测试来源的 Go 实现、Web 描述和选用它的产品清单。执行 `python3 scripts/check-reference-source.py`，脚本在临时目录添加该来源，验证搜索、去重、选择、固定版本读取、标签显示与物理移除。Go 测试的实际响应交给 Web 组件使用。移除后检查依赖、组件导入和真实请求集合。参见[来源扩展说明](../../plugins/reference/README.md)。

## 前端插件接口

前端入口在 `register(registry)` 中登记贡献。插件只能导入 `web/src/plugins/api` 和 `web/src/components/ui`，其余核心代码由 lint 拦下。

| 接口 | 用途 |
| --- | --- |
| `registry.registerReference(feature)` | 提供 `@ 引用` 的选择器、标签和来源 |
| `registry.registerConversationWidget(placement, widget)` | 在对话工具栏（`toolbar`）或输入框上方（`composer`）加入组件。`surfaces` 选择出现的界面，`order` 决定与核心按钮的先后，`bindings(context)` 从宿主上下文生成组件属性，返回 `undefined` 时不显示 |
| `ConversationWidgetContext` | 宿主通过 `surface` 指定会话界面，通过 `workspace.target` 传入会话 ID 和可选的轮次 ID |
| `featureHttp.request` | 带核心凭据与错误处理的 API 请求 |
| `renderMarkdown`、`codeHighlighter` | 核心的 Markdown 渲染和代码高亮，插件共用同一份依赖 |
| `ApiSchemas` | 各插件 `openapi/components/` 汇总生成的结构类型，发布构建使用入选产品的契约 |

引用组件的宿主在 `web/src/components/conversation/`，交互实现在 `plugins/reference/web/`。宿主通过插件注册表选择组件。

| 宿主 | 插件实现 | 关闭引用插件时 |
| --- | --- | --- |
| `ReferencePickerHost.vue` | `ReferencePicker.vue` | 不显示选择器 |
| `ReferenceChipHost.vue` | `ReferenceChip.vue` | 保留消息中的 `@标签` 文字 |
| `ComposerReferenceChipsHost.vue` | `ComposerReferenceChips.vue` | 保留默认插槽中的输入框 |

插件目录没有自己的 `package.json`，需要的第三方库由核心通过 `web/src/plugins/api` 转出。插件的前端单测放在插件自己的 `web/` 目录中，以 `.test.ts` 结尾，随前端测试一起运行。

### 在 IDE 中开发插件

用 IDE 打开仓库根目录，在 `web/` 下执行 `npm ci`。编辑 Vue 组件时启用 Vue 语言支持。若编辑器在安装依赖前已打开，可以重启 TypeScript 和 Vue 语言服务。

[插件 TypeScript 项目](../../plugins/tsconfig.json) 继承 [Web 配置](../../web/tsconfig.json)，自动包含 `plugins/*/web/` 下的 `.ts`、`.vue` 和测试。`@/` 指向 `web/src/`，Vue 和测试依赖来自 `web/node_modules/`。新增插件无需单独安装依赖或复制配置。

在 `web/` 执行 `npm run check:plugins` 可检查工作区里所有插件的前端源码，包括当前产品未选择的插件。`npm run lint` 也会执行这项检查。产品构建继续按生成的注册表选择前端入口。
