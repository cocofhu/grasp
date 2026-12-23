# Grasp 编译期插件开发指南

业务能力在构建时选定。每份产品由一个 Go 程序、接口文档、编译清单和按需生成的 Web 静态文件组成。运行时按生成的 Go 调用顺序组装依赖，无需扫描目录或下载代码。所有插件与服务进程共享权限，部署前需要审查源码。部署与故障演练见[运维指南](../../deploy/README.md)。

## 从目录找代码

```text
go.mod                            Grasp 服务、插件和构建工具
kernel/
  registry/                       类型槽、注册表、冲突检查与冻结
  lifecycle/                      顺序启动、失败回滚与逆序释放
  scope/                          取消、等待和停止接收后台工作
cmd/
  gen-plugins/                    读构建清单，产生装配代码及发布清单
  grasp/                          进程入口、运维命令、跨域编排与生成的构造调用
profiles/                         full、headless、development、minimal
deploy/                           运行配置与故障演练说明
plugins/<name>/                   每个插件的 plugin.go、README.md、清单、实现与测试
internal/                         共享数据类型、配置、生成器支持和工程检查
architecture.json                 全局分层、共享包、跨模块事务及扩展点
web/                              前端应用、公共组件和测试
sandbox-gateway/                  独立发布的 Runner、Runtime 和连接协议
```

根模块覆盖 Grasp 应用。网关、沙箱内部程序和连接协议有独立的构建、镜像和测试流程。目录中的一个 Go 包只要承担了具体职责就有保留价值，只有文档的空业务包无需存在。`plugin.yaml` 描述可编译的功能和构造依赖。插件目录下的 `architecture.json` 记录模块职责、允许的依赖和 HTTP 路由前缀，供开发检查和覆盖率统计使用。

模块的 `dir` 相对当前清单目录解析，子包归最近的模块。只有归属不同的包才需要写入 `packages`，例外仅对该包生效。比如 `plugins/conversation/queue` 下新增的存储子包自动归入 `turnqueue`。各表的归属取自插件注册的 Schema，检查时还会核对模型定义所在的包。裁剪构建只装配入选插件，仓库级检查仍覆盖全部模块。

## 插件目录

每个含 `plugin.yaml` 的插件根目录都要有 `plugin.go` 和链接到它的 `README.md`，与清单和代码一起维护。说明插件的职责和启用范围、依赖从哪里来、提供哪些能力、配置或启停时要注意什么，并给出从仓库根目录可运行的验证命令。详细的表归属、模块边界和扩展契约可链接到相应的 `MODULE.md` 或 `SEAM.md`。

| 插件 README | 从这里查什么 |
| --- | --- |
| [storage](../../plugins/storage/README.md) | 数据库连接池、表模型、消息负载、附件和恢复点 |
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
| [page-harness](../../plugins/page-harness/README.md) | HTML 预览中的元素选取、聊天抽屉和同源脚本 |
| [http](../../plugins/http/README.md) | HTTP 路由、中间件与 WebSocket |
| [mcp](../../plugins/mcp/README.md) | 会话授权、工具发现与调用 |
| [web](../../plugins/web/README.md) | 浏览器入口、静态文件与前端路由 |

## 选定产品

| Profile | 插件数 | MCP 工具绑定 | Web | 引用来源 | 工作区改动 | Redis 支持 |
| --- | ---: | ---: | --- | --- | --- | --- |
| full | 15 | 15 | 有 | 会话、产物、GitHub | 有 | 可选 |
| headless | 14 | 15 | 无 | 会话、产物、GitHub | 有 | 可选 |
| development | 14 | 15 | 有 | 会话、产物 | 有 | 无 |
| minimal | 10 | 6 | 无 | 无 | 无 | 无 |

四个产品默认包含 [Page Harness](../../plugins/page-harness/README.md)，它与 Web 可以独立裁剪。[无工具栏的测试清单](../../cmd/gen-plugins/testdata/without-page-harness.yaml) 保留 Web 和预览代理。生成器同步更新路由、产品 OpenAPI 和 `web/src/plugins/selection.generated.ts`。前端按同一选择决定是否发布脚本和申请聊天抽屉票据。

安装兼容性沿用原有的产品标识。HTTP 1.0.0 自带脚本，HTTP 1.1.0 与 Page Harness 1.0.0 的原始路由组合对外提供相同能力。[生成器](../../cmd/gen-plugins/schema.go) 在计算标识时保留这一组合的历史身份，`profile.json` 仍列出实际插件。移除脚本、改变接口或升级上述版本会得到不同标识。数据库仍严格核对产品与表结构。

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
5. 产品标识由插件名、版本、部分来源、路由、工具及能力等声明计算。数据库另外核验实际表结构。修改会改变节点协作语义的行为时应更新版本。相同声明不能证明二进制完全相同，部署仍需核对发布文件摘要。

| 清单项 | 用法 |
| --- | --- |
| `exports` / `requires` | 发布命名能力并声明产品必须包含哪些能力。实际传参由 Go 字段决定。 |
| `optional` | 可选服务。缺席时仍能启动。例如会话只依赖通知接口，未启用 Redis 时按游标轮询。 |
| `imports` / `public` | 直接引用另一个插件的公开包。导入关系参与排序，不额外增加构造参数。目标必须公开对应的子包。 |
| `service` / `inputs` / `ownsResources` | 分别表示基础服务、需要宿主提供本包的 `Options`、需要登记已取得资源的释放函数。 |
| `extension` / `parts` | 加载功能入口及选定来源。Go 和 Web 由同一选择产生。 |
| `schemas` / `seeds` | 由数据所有者提供模型与首次初始化函数。Storage 按驱动执行建库并校验快照。 |
| `tools` / `routes` / `mount` | 生成工具、授权清单和 HTTP 挂载表。对应的路由实现、说明和测试随插件维护。 |
| `shared` | 逐包声明生产代码实际引用的共享包。跨插件引用必须通过 `imports` 和对方的 `public` 校验。 |
| `provides` | 声明插件实现的扩展点，由全局清单核对提供者。 |

遇到依赖环，先区分构造依赖和消费端接口。由调用方定义接口，在组合根把提供者传进去。两个方向都需要同一数据结构时，将稳定的数据结构放入共同的协议包。MCP 和预览共用 `internal/models/preview`，工具绑定则由生成器汇总。

## 从一个字段追到提供方

以引用会话里的产物为例。开发者可以沿着下面的顺序，从消费方查到数据访问权限由谁提供。

1. [产物来源](../../plugins/reference/parts/artifact/actions.go) 在 `Inputs.Artifacts` 请求 `artifactapi.ReferenceAccess`，包含搜索、版本查询和读取能力。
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
    MaxBytes  int64                                      `cap:"storage.max-file-bytes"`
    LockSpace func(*gorm.DB, string) error               `cap:"projects.lock-space"`
    Members   func(*gorm.DB, string) ([]api.Repo, error) `cap:"projects.members"`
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

[项目适配器](../../internal/featurewire/features.go) 显式列出可以借给功能插件的数据库、存储限制、工作区操作和引用读取接口。`Members` 只返回已就绪的仓库。旧消费者通过 `Connect` 统一接收已完成的结果。插件间复用字段时无需再调用 `Provide`。能力发布不会额外授予 Go 导入权限，仍需遵守 `shared`、`imports` 和 `public`。

### 同一个入口在什么时候执行

| 阶段 | 选择条件与插件 | 输入从哪里来 |
| --- | --- | --- |
| 基础服务 | `service: true`。Storage、Identity、Agent、Projects、Redis、Conversation | [openServices](../../cmd/grasp/services_gen.go) 提供上下文、启动配置及声明过的 `Options`，并把前序服务的输出传给下游。`grasp init` 到此为止。 |
| 节点 | `server: true` 且未标记 `service` 或 `extension`。MCP、Sandbox、Agent Loop、HTTP、Page Harness、Web | Runner 就绪后，[loadRuntime](../../cmd/grasp/plugins_gen.go) 可使用启动上下文、配置、基础服务和前序节点插件的输出。 |
| 项目功能 | `extension: true`。Artifact、Reference、Workspace Changes | 项目和会话就绪后，[loadFeatures](../../cmd/grasp/plugins_gen.go) 使用项目适配器和本阶段前序插件的输出。测试也可以单独装配这一阶段。 |

同一插件只属于一个阶段。提前请求后续阶段的能力会在生成时失败。选用 `optional:"true"` 也不能反向依赖已经入选的后续插件。

[Redis](../../plugins/redis/plugin.go) 通过 `queue.wakeups` 提供通知接口。[Conversation](../../plugins/conversation/plugin.go) 声明同名的可选 `turnqueue.Wakeups`。完整产品在 Redis 构造成功后取一次输出，精简产品传 `nil`，不导入 Redis。队列始终以数据库为准。未编入 Redis 却设置 `GRASP_REDIS_URL` 会使服务启动报错。

### 配置、启动和关闭

已有的进程级设置经 `Bootstrap.Config` 显式注入。插件自己的配置类型留在插件包内，用 `env.DecodeConfig` 读取。插件先设置默认值，再严格解码自己在 `plugins.<插件名>` 下的 YAML，最后检查业务约束。缺省时保留默认值。只有入选且调用解码的插件会校验自己的配置段，私有配置随重启生效。[工作区改动配置](../../plugins/workspace-changes/README.md) 演示了如何读取清理间隔。

- 基础服务由 [registry.Open](../../kernel/registry/service.go) 逐个注册和启动。数据库、账本和 Redis 连接需要在后续构造前就绪。取得资源就调用 `env.OnStop`，即使构造同时返回了错误也要登记。生成代码根据 `ownsResources` 核对成功路径。
- 节点和项目功能在注册时构造内存对象，至多用 `env.OnStart` 登记一次启动操作。此时不启动后台工作。
- `Host.Start` 冻结注册表，按依赖顺序执行启动操作。启动函数返回本次获取资源对应的释放函数和错误。
- 部分启动失败时，同时返回释放函数和错误。[生命周期管理](../../kernel/lifecycle/lifecycle.go) 先释放当前步骤，再逆序释放此前的步骤。注册失败时后台工作尚未开始。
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
public: [api]
```

在 `plugins/example/plugin.go` 声明依赖和输出。下面的 `New` 由本包实现，`Storage` 只暴露实际使用的方法。

```go
type Storage interface{ Database() *gorm.DB }
type Inputs struct {
    Storage Storage `cap:"storage"`
}
type Outputs struct {
    Reader *Service
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
    return Outputs{Reader: New(in.Storage.Database())}, nil
}
```

在同目录的 `README.md` 链接 `[Register](plugin.go)`，写清输入、输出、生命周期和验证命令。将插件加入需要它的产品，在消费者声明 `requires`。独立插件只给自身增加注册、实现和测试，跨域编排交给组合根。CI 要同时检查完整构建和移除该可选能力后的构建。

- 新增引用来源时，在 `plugins/reference/parts/<名称>` 导出 `Install`，在 `plugins/reference/web/parts/<名称>.ts` 导出 `sources`。把名称加入插件声明和目标 Profile。共享搜索通道需要约定唯一的搜索实现。细节见[来源契约](../../plugins/reference/api/SEAM.md)。
- 新增 HTTP 接口时，由插件的 `routes.Mount` 选择经过鉴权的分组。通过窄接口获取授权主体和作用域，服务层再次检查会话或项目所有者。声明方法和路径，补齐 `server/openapi` 和归属清单。生成的 `plugins/http/router/mounts_gen.go` 只导入被选择的路由。
- 新增 MCP 工具时，在 `tools.Bind` 返回声明和实现。工具绑定、授权候选和前端分组分别生成在 `plugins/mcp/host`、`plugins/agent/api/grants` 与 `web/src/plugins`。覆盖列表和直接调用两个入口，特别检查无权限与会话成员撤销。创建工作区与交接须显式授权。
- 新增数据表时，更新所属插件的 `schema.Tables`、模块清单、三种数据库的结构快照及 `internal/serverschema` 测试。在同一个事务中传递 `database.WithTx` 上下文。新建第二个数据库池会破坏租户和事务边界。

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
| `ApiSchemas` | `server/openapi/components.yaml` 生成的数据结构类型 |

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
