# Grasp 编译期插件开发指南

业务能力在构建时选定。每份产品由一个 Go 程序、接口文档、编译清单和按需生成的 Web 静态文件组成。运行时按生成的 Go 调用顺序组装依赖，无需扫描目录或下载代码。所有插件与服务进程共享权限，部署前需要审查源码。部署与故障演练见[运维指南](../../deploy/README.md)。

新增或调整业务边界前，先用[插件设计准则](plugin-design.md)确定数据所有者、最小对外能力以及裁剪时需要验证的入口。各插件 README 记录本插件的具体约束。

## 从目录找代码

```text
go.mod                            Grasp 服务、插件和构建工具
kernel/
  i18n/                           语言选择和独立词典渲染
  errors/                         通用错误、错误分类和响应协议
  config/                         读取环境变量与解析时长
  registry/                       类型化装配、注册表、冲突检查与冻结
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
  openapi/                        业务接口和自有的请求、响应定义
  web/plugin.ts                   浏览器入口，仅提供主站功能的插件需要
  web/contracts/                  其他插件允许导入的前端契约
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
| [code-hosting](../../plugins/code-hosting/README.md) | GitHub 和 GitLab 仓库地址、凭据范围及 GitHub API 地址 |
| [identity](../../plugins/identity/README.md) | 安装标识、账户权限、审计和分享 |
| [usage](../../plugins/usage/README.md) | Token 用量账本、报告恢复、统计、明细和计价 |
| [agent](../../plugins/agent/README.md) | Agent 目录、凭据、模型绑定与工具授权 |
| [projects](../../plugins/projects/README.md) | 仓库、项目、多仓工作区与独立快照 |
| [sandbox](../../plugins/sandbox/README.md) | 共享沙箱、网关、运行时和恢复 |
| [ssh-gateway](../../plugins/ssh-gateway/README.md) | SSH 监听、接入验证、状态接口和本地 IDE 入口 |
| [conversation](../../plugins/conversation/README.md) | 会话、消息、队列、租约、回执和事件 |
| [redis](../../plugins/redis/README.md) | 可选的跨节点通知与轮询 |
| [agent-loop](../../plugins/agent-loop/README.md) | 轮次执行、任务交接与会话分配查询 |
| [preview](../../plugins/preview/README.md) | 应用预览登记、地址策略和问题反馈 |
| [desktop-browser](../../plugins/desktop-browser/README.md) | 沙箱桌面、音频、控制和剪贴板 |
| [artifact](../../plugins/artifact/README.md) | 产物版本、文件交付和读写接口 |
| [reference](../../plugins/reference/README.md) | 引用搜索、来源注册和前端组件 |
| [workspace-changes](../../plugins/workspace-changes/README.md) | 改动捕获、快照查询和归档回收 |
| [page-harness](../../plugins/page-harness/README.md) | HTML 预览中的元素选取、聊天抽屉和同源脚本 |
| [http](../../plugins/http/README.md) | HTTP 路由、中间件与 WebSocket |
| [mcp](../../plugins/mcp/README.md) | 会话授权、工具发现与调用 |
| [web](../../plugins/web/README.md) | Go 侧静态文件和 SPA 回退 |

## 选定产品

先查 [Core 插件规约与可裁剪清单](plugin-design.md#grasp-服务端的-core-插件规约)，确认目标产品的必需能力和选装功能缺席时的行为。必需的业务能力留在提供方插件中。消费者通过 `Inputs` 取得公开操作，跨插件读取沿用所属模块提供的查询和当前事务。以 [Artifact](../../plugins/artifact/plugin.go) 为例，产品可以裁掉它，启用它时必须同时注入会话目录范围和会话写入锁。

| Profile | 插件数 | MCP 工具绑定 | Web | 引用来源 | 工作区改动 | 聊天增量 Redis 插件 |
| --- | ---: | ---: | --- | --- | --- | --- |
| full | 20 | 15 | 有 | 会话、产物、GitHub | 有 | 有 |
| headless | 19 | 15 | 无 | 会话、产物、GitHub | 有 | 有 |
| development | 19 | 15 | 有 | 会话、产物 | 有 | 无 |
| minimal | 13 | 6 | 无 | 无 | 无 | 无 |

`full`、`development` 和 `headless` 选择 Desktop Browser 和 SSH Gateway。`minimal` 和[仅移除 SSH 网关的测试清单](../../cmd/gen-plugins/testdata/without-ssh-gateway.yaml)保留账户公钥管理、内置终端和浏览器 IDE，移除 SSH 监听器、配置、状态路由、OpenAPI 操作及配套页面组件。`minimal` 和[无桌面测试清单](../../cmd/gen-plugins/testdata/without-desktop-browser.yaml)保留应用预览，移除桌面服务和六个入口。

四个产品默认包含 [Page Harness](../../plugins/page-harness/README.md)，它与 Web 可以独立裁剪。[无工具栏的测试清单](../../cmd/gen-plugins/testdata/without-page-harness.yaml) 保留 Web 和预览代理。[产品选择](../../internal/buildmanifest/manifest.go) 将 Web 与 Page Harness 同时入选的结果写入 [Gin 挂载表](../../plugins/http/router/mounts_gen.go) 和[浏览器清单](../../web/src/plugins/selection.generated.ts)。只有此时才装配 Page Harness 的 `embed` 部分，挂载嵌入路由、发布嵌入页并为直接预览申请聊天抽屉票据。新库随该部分创建 `embed_tickets` 和 `embed_sessions` 两张表。单独选中 Page Harness 时，取点只在预览页显示元素路径。

| 构建清单 | Web | Page Harness | 嵌入操作数 | 应用代理 | `GET /preview-pick.js` |
| --- | --- | --- | ---: | --- | --- |
| `full` | 有 | 有 | 21 | 有 | 200 |
| `without-page-harness` | 有 | 无 | 0 | 有 | 404 |
| `headless`、`minimal` | 无 | 有 | 0 | 有 | 200 |
| `core-only` | 无 | 无 | 0 | 有 | 404 |

[诊断命令](../../cmd/doctor/main.go) 和服务端使用同一份构建选择。`doctor --run-demo` 始终验证沙箱创建和清理。构建未选择 Artifact 时会打印跳过隔离检查的原因，选中后诊断端点返回 404 会导致检查失败。

[生成器](../../cmd/gen-plugins/product.go) 先核对各插件的路由声明，再用同一条件裁剪产品路由清单和 OpenAPI。完整的[嵌入操作清单](../../cmd/gen-plugins/product_test.go) 包含两个产物操作和一个引用搜索操作，分别要求选中 Artifact 和 Reference。引用下载仅在选中产物来源后挂载，未选择 GitHub 来源时搜索契约省略对应筛选参数。

四个产品都使用 Code Hosting 的仓库凭据规则。只有 `full` 和 `headless` 选择了 `parts.reference` 中的 `github`，可以在会话里引用 GitHub 条目。

表中是可绑定工具数。用户最终可见的列表还要通过会话授权、工具用途与当前资源的检查。minimal 保留任务执行、项目、沙箱、HTTP、MCP 和交接，移除产物与引用等可选实现。编码工具的选择独立使用 `codingTools`，省略时选择全部。

`minimal` 保留会话消息所需的附件类型、通用预览和经授权的沙箱文件访问。产物预览固定、按版本下载、嵌入页产物列表以及工作区差异的刷新与归档，由相应的选装插件提供。裁剪检查会核对未选插件的依赖、脚本和专属方法。

```bash
# 在仓库根生成和检查默认产品
go run ./cmd/gen-plugins
go run ./cmd/gen-codingtools
go run ./cmd/gen-plugins -check
go run ./cmd/gen-codingtools -check

# 在空的输出位置生成一份独立产品
python3 scripts/build-profile.py minimal --output /tmp/grasp-minimal --verify --smoke
```

发布脚本只复制 Git 已跟踪的文件。新增文件应先加入索引。每次构建使用私有工作目录，先生成代码并核对路由、声明和授权，再物理删除未选择的插件及来源，检查 `go list -deps` 并重新构建和测试。带 Web 的冒烟测试需要在仓库的 `web` 安装 Playwright 及 Chromium。输出含 `grasp`、`profile.json`、`openapi.json`、`packages.txt`，带 Web 的产品还含 `web/dist`。清单记录文件 SHA-256、构建的 `ProductID` 和安装的 `DataID`。

[只含 Core 的测试清单](../../cmd/gen-plugins/testdata/core-only.yaml) 从 `minimal` 去掉 `page-harness`，保留 12 个插件。启动 Docker 后，在仓库根目录运行以下命令。脚本使用独立的 PostgreSQL 16 容器和本地模拟的 S3 服务，无需修改工作树或 Git 索引。

```bash
work="$(mktemp -d)"
python3 -m venv "$work/venv"
"$work/venv/bin/pip" install 'moto[server]==5.2.7'
PATH="$work/venv/bin:$PATH" python3 scripts/build-profile.py core-only --output "$work/product" --verify --smoke
```

构建会在私有副本中删除 `artifact`、`reference`、`workspace-changes`、`redis`、`web` 和 `page-harness` 目录，检查剩余目录和 `go list -deps ./cmd/grasp`。可在 `$work/product/profile.json` 和 `$work/product/packages.txt` 核对结果。冒烟测试从空库安装，用新会话登录，重复提交同一创建请求，确认两次返回同一 ID 且项目列表只有这一项，并检查 `/preview-pick.js` 返回 404。

## 依赖怎样进入二进制

1. `internal/buildmanifest` 严格读取 `profiles/*.yaml` 与每个入选目录的 `plugin.yaml`。同一能力只能有一个提供者。同名工具、重复路由和重复表提供者均会中止生成。同一 HTTP 方法下，共享路径前缀的参数必须同名，匹配剩余路径的通配符不能与同级静态或参数路由共存。
2. 对所有必需依赖、选中的可选依赖和直接导入做拓扑排序。缺失依赖或出现循环时报告依赖路径。没有相互依赖的项遵循清单顺序。
3. 所有入选的服务端插件都在根目录 `plugin.go` 声明 `Inputs`、`Outputs` 和 `Register`。插件只声明外部依赖和对外发布的能力，包内的构造函数由插件自己调用。
4. 生成器按类型或 `cap` 名称连接输入和输出，合并字段依赖与清单依赖排序，生成显式的 Go 调用。可选能力缺席时注入 `nil`。
5. [生成器](../../cmd/gen-plugins/schema.go) 按插件名、版本、所选部件、路由、扩展点、MCP 工具和编码工具计算 `ProductID`，用于辨认构建。路由按集合计算。初始化和启动使用独立的 `DataID`，并核对租户和实际表结构。

[构建脚本](../../scripts/build-profile.py) 和镜像构建使用 `gen-plugins -schema-dir` 在私有目录暂存 SQLite、MySQL、PostgreSQL 的表定义。选择范围来自插件清单的 `tables` 和安装表 `grasp_bootstrap`。每张表按审核过的快照整块复制，缺少定义或重复声明会阻止构建。仓库保留三份完整快照。直接运行 `go build` 时仍使用仓库快照，启动时按注册的模型筛选并校验。

内置产品在 [profile](../../profiles/) 中固定 `dataID`，通过 `compatibleDataIDs` 列出使用相同数据的历史版本。仅变更路由或工具时保持数据标识不变。需要改变存量数据语义时，明确安排迁移。自定义构建默认按选中的插件、部件、表提供者、初始化和租户提供者计算数据标识。已有自定义安装升级前，确认数据兼容后在清单的 `dataID` 中填写原有标识。

| 清单项 | 用法 |
| --- | --- |
| `exports` / `requires` | 发布命名能力并声明产品必须包含哪些能力。实际传参由 Go 字段决定。 |
| `optional` | 声明可选的构造依赖。提供者入选时参与排序。Go 输入能否缺省由字段的 `optional:"true"` 决定。 |
| `imports` / `public` | 跨插件导入要求目标子包列入对方的 `public`。若已在 `requires` 声明目标插件，无需重复写入 `imports`。仅导入时用 `imports`，参与排序但不增加构造参数。 |
| `service` / `inputs` / `ownsResources` | 分别表示基础服务、需要宿主提供本包的 `Options`、需要登记已取得资源的释放函数。 |
| `extension` | 选择 Go 的功能注册阶段。 |
| `web` / `parts` | 选择浏览器入口和子功能。Go 和 Web 使用同一份子功能清单。 |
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

[工作区改动](../../plugins/workspace-changes/plugin.go) 声明了四项输入和两项输出。

```go
type Inputs struct {
    DB        *gorm.DB
    MaxBytes  int64                                             `cap:"storage.max-file-bytes"`
    LockSpace func(*gorm.DB, string) error                      `cap:"projects.lock-space"`
    Members   func(*gorm.DB, string) ([]changesapi.Repo, error) `cap:"projects.members"`
}

type Outputs struct {
    Observers *capture.Hooks
    Reader    changesapi.Reader
}
```

| 声明 | 生成时怎样处理 |
| --- | --- |
| 普通导出字段 | 按 Go 类型身份匹配，支持类型别名，字段名可以不同。禁止嵌入字段。 |
| `cap:"名称"` | 只匹配同名输出，再检查提供方类型能否赋给输入。可区分多个相同类型的值，也可让两边独立声明窄接口。 |
| `optional:"true"` | 限指针或接口。缺少提供者时传 `nil`，重复提供或同名类型不兼容仍会报错。 |
| `group:"名称"` | 提供者在 `Outputs` 发布一个值。消费者用同名切片接收全部入选实现，元素可以是本地小接口。 |
| `parts:"true"` | 每个功能入口至多声明一个这样的切片，收集产品选中的有序部件。 |
| `Outputs` | 只发布列出的能力。注册失败会中止装配。指针、接口和函数输出会检查 `nil`，包括接口中持有的空指针。 |

**多个插件实现同一接口**　需要全部实现时，提供方和消费方都声明 `group`。组名由扩展点定义方维护，建议使用带插件名的名称。每个插件每组最多贡献一个值。组成员只参与集合装配，不能同时标记 `cap`、`plugin`、`optional` 或 `parts`。同名组中的每一项都必须能赋给消费者的元素类型。生成器会指出不兼容的字段和来源。配置入口 `Bootstrap` 不能声明组。

- 生成时依次收集基础服务、节点插件和项目扩展，同一阶段按加入类型依赖后的最终构造顺序收集。构造、部件、连接和协议适配器读取相同顺序。消费者的构造依赖包含全部提供者，循环依赖或需要晚期提供者会使生成失败。后者可以改用 `Bindings` 在 `Connect` 接收完整集合。
- 每个消费字段获得独立切片，引用同一批已经注册的服务。没有入选提供者时切片为 `nil`，长度为零，可直接遍历。业务必须有实现时由消费者校验。移除提供者后重新生成并构建，无需在请求中发现插件。
- 插件、部件、HTTP 路由和 MCP 工具的 `Inputs` 都可接收组。插件自身的可选部件仍用 `parts`。需要按键检索、拒绝重名并冻结映射时使用 [registry.Table](../../kernel/registry/registry.go)。不要再把已经注入的服务发布到全局表。
- [独立项目测试](../../internal/plugintest/references.go)不启动节点服务。用 `AssembleWithNodeInputs` 给生成的 `NodeInputs` 传入测试实现。功能入口和部件填写各自的 `Inputs`，项目扩展的连接参数和 Agent Loop 填写各自的 `Bindings`。单项支持类型或 `cap` 匹配，集合只替换节点贡献，保留基础服务、节点和项目贡献的原有顺序。生产装配始终使用真实节点输出。
- 测试装配只在能力名和接收类型同时匹配时，为未设置的必需字段注入默认实现。例如 `agent-loop.project` 使用项目替身，显式传入的实现优先。缺失必需指针、接口或函数会在构造前报出具体字段。可选依赖可以省略，集合缺省为空，集合里的空实现会被拒绝。见[双装配入口测试](../../cmd/gen-plugins/test_assembly_test.go)。
- 构造顺序、组合变化、切片隔离与失败用例见[集合装配测试](../../cmd/gen-plugins/groups_test.go)和[协议适配器测试](../../cmd/gen-plugins/adapters_test.go)。

[生成器](../../cmd/gen-plugins/bindings.go) 从 [Storage](../../plugins/storage/plugin.go) 的 `DB`、`MaxFileBytes` 和 [Projects](../../plugins/projects/plugin.go) 的 `LockSpace`、`Members` 直接填充这四个字段。`Members` 只返回已就绪的仓库。

插件之间用 `Inputs` 和 `Outputs` 传参。项目启动时，[生成代码](../../cmd/grasp/plugins_gen.go) 把 Workspace Changes 的 `Observers` 交给 Agent Loop，把 `Reader` 和 `agent-loop.project` 交给[差异路由](../../plugins/workspace-changes/routes/routes.go)。未选中插件时，Agent Loop 收到的观察器为 `nil`，路由输入和挂载调用都不生成。

### 同一个入口在什么时候执行

| 阶段 | 选择条件与完整产品的注册顺序 | 何时执行 |
| --- | --- | --- |
| 基础服务 | `service: true`。Storage、Code Hosting、Identity、Redis、Agent、Projects、Conversation | [openServices](../../cmd/grasp/services_gen.go) 逐个注册并启动。`grasp init` 到此为止，随后释放资源。 |
| 节点 | `server: true` 且未标记 `service` 或 `extension`。MCP、Sandbox、Agent Loop、Preview、HTTP、Web | Runner 就绪后，[loadRuntime](../../cmd/grasp/plugins_gen.go) 注册节点插件。MCP 和 HTTP 共同使用 Preview 提供的服务。 |
| 项目功能 | `extension: true`。Artifact、Reference、Workspace Changes、Page Harness | 节点注册后、启动前，[loadFeatures](../../cmd/grasp/plugins_gen.go) 注册功能及所选来源，随后连接各插件的输出，安装 MCP 工具并填充 HTTP 路由输入。 |

每个插件只在一个阶段注册。各阶段都能使用 [Bootstrap](../../cmd/grasp/config/bootstrap.go)、前面阶段及本阶段前序插件的输出。`Options` 只传给声明它的基础服务。缺少必需输入、重复提供、依赖成环或提前依赖后续阶段都会让生成失败。可选依赖一旦入选也要遵守阶段顺序。

[Redis](../../plugins/redis/plugin.go) 通过 `queue.wakeups` 提供通知接口。[Conversation](../../plugins/conversation/plugin.go) 声明同名的可选 `turnqueue.Wakeups`。完整产品在 Redis 构造成功后取一次输出，精简产品传 `nil`，不导入聊天通知插件。所有产品均要求 `GRASP_REDIS_URL`，Agent 通过独立连接共享设备授权会话。

### 路由、工具和项目连接

[Knowledge 示例](../../cmd/gen-plugins/testdata/knowledge-example/README.md) 把一个使用数据库的查询函数同时交给 HTTP、MCP 和网页。配套测试验证两个入口共享同一个序号计数器。示例只参与隔离验证。

1. 插件根目录的 `Register` 取得 `*gorm.DB`，返回带有 `cap:"knowledge.search"` 的函数。每次创建产品实例时都会生成独立闭包。
2. 路由包和工具包分别定义自己的 `Inputs`。名称可按用途选择，带标签的字段按能力名和 Go 可赋值规则配对，无标签字段按相同类型配对。接口和指针可用 `optional:"true"` 声明可选依赖。
3. 生成器按当前插件的清单设置 `g.HasPart(name)`，可以据此挂载来源专用路由。路由使用 `Mount(g mount.Groups, in Inputs)`，需要请求上下文接口时用 `Mount(g Groups, h Handlers, in Inputs)`。工具返回 `[]toolapi.Tool`，使用 `Bind(in Inputs)` 或 `Bind(host Host, in Inputs)`。只用宿主功能的已有入口仍可使用 `Mount(g, h)` 和 `Bind(host)`。
4. 生成器先创建所有实例，再把已检查的输出交给适配器。适配器可以读取自己所属插件的输出。工具注册阶段只创建处理函数。所有涉及会话的读取和修改都在实际授权通过后执行。

```go
// plugins/knowledge/routes/routes.go
type Inputs struct {
    Find func(context.Context, string) (string, error) `cap:"knowledge.search"`
}

func Mount(g mount.Groups, in Inputs) {
    g.API.GET("/knowledge", func(c *gin.Context) {
        text, err := in.Find(c.Request.Context(), c.Query("q"))
        if err != nil {
            c.Status(http.StatusServiceUnavailable)
            return
        }
        c.JSON(http.StatusOK, gin.H{"result": text})
    })
}
```

需要在全部构造完成后接收项目插件能力的插件，可定义 `type Bindings struct { ... }` 和 `func (o Outputs) Connect(in Bindings) error`。完整服务器会执行所有连接，独立项目装配也会执行已选项目扩展的连接并传递错误。独立装配使用节点替身，不启动节点服务。`grasp init` 只打开基础服务。`Connect` 必须用 `Outputs` 值接收器，指针接收器可替换已校验的字段，生成时会被拒绝。连接阶段只能把依赖交给已创建的服务，不应发布新的输出或发起业务请求。误用 `Inputs` 提前请求晚期能力会在生成时失败。缺少声明、类型不匹配和重复提供同样会阻止生成。

[生成器](../../cmd/gen-plugins/transport.go) 按实际调用检查 `Mount` 与 `Bind` 的参数类型，以及 `Bind` 返回值能否赋给 `[]tool.Tool`。可以使用实际传入的宿主所实现的窄接口。由 [MCP.Connect](../../plugins/mcp/plugin.go) 接收 Agent Loop 的会话授权来源，工具整批安装成功后才能调用。项目服务确定后，宿主向 [HTTP](../../plugins/http/handlers/runtime.go) 一次交付 `handlers.Runtime`。必需依赖通过校验后才能构建路由。

[Agent Loop](../../plugins/agent-loop/project.go) 在 `Connect` 校验引用、交付与工作区观察器，再由 `Project.Open` 连接工作区、沙箱与会话。宿主依次恢复沙箱和会话索引，然后打开预览，最后对外提供服务。连接失败会中止启动，避免以部分装配的状态处理请求。

在插件目录新增独立架构模块时，可在该目录的 `architecture.json` 顶层使用 `"assembly": ["knowledge"]` 显式声明组合根要调用的本地模块。只能列出同文件声明的模块。重复、跨插件、缺失或未使用的依赖均会被检查。沿用已有架构模块时仍按现有归属填写 `packages`。

### 配置从哪里来

- 必选插件在 `plugins/<name>/settings/` 定义部署配置的类型、默认值、环境变量和校验逻辑。[进程配置](../../cmd/grasp/config/sections.go) 汇总各插件的顶层配置段，环境变量优先于 YAML 文件，文件优先于默认值。`Bootstrap` 只共享 `Context`。其他字段用 `plugin:"名称"` 限定接收者，插件只取得所属配置、指定的值或读取本分区的函数。生成器会拒绝跨插件读取和从插件导入宿主配置。例如 [Preview](../../plugins/preview/plugin.go) 用启动快照生成预览地址策略，修改后重启生效。
- 可裁剪插件可以在 `Register` 中设置默认值，再用 [`env.DecodeConfig`](../../kernel/registry/feature.go) 严格读取 `plugins.<插件名>`，最后检查业务约束。插件未入选时无需加载该段。示例见[工作区改动的清理间隔](../../plugins/workspace-changes/README.md)。
- [配置文档生成器](../../cmd/gen-configdoc/options.go) 汇总 `cmd/grasp/config/options.json` 和各插件的 `settings/options.json`。修改配置说明后执行 `go run ./cmd/gen-configdoc -out docs/reference/CONFIGURATION.md`。

### 启动和关闭

- 基础服务由 [registry.Open](../../kernel/registry/service.go) 逐个注册和启动。数据库、账本和 Redis 连接需要在后续构造前就绪。取得资源就调用 `env.OnStop`，即使构造同时返回了错误也要登记。生成代码根据 `ownsResources` 核对成功路径。
- 节点和项目功能分别由 [`Host.Assemble`](../../kernel/registry/plugin.go) 批量注册。生成器把构造函数返回的 `Outputs` 直接传入下一步的 `Inputs`，全部构造成功后再调用 `Connect`。测试装配复用相同的绑定表达式。构造、部件安装或输出校验失败会阻止宿主启动。
- [connectAndStart](../../cmd/grasp/services.go) 会在节点钩子运行前完成所有项目构造、连接和适配器安装。任一连接失败，节点和项目宿主都会拒绝启动。此时尚未打开工作区、恢复沙箱或发布路由。项目后台任务在对账之后由 `startBackground` 启动。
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
- 新增数据表时，在所属插件的 `schema.Tables()` 返回 GORM 模型，在 `plugin.yaml` 的 `schemas` 声明目录，在 `tables` 列出实际 SQL 表名。运行 `go run ./cmd/gen-plugins` 后，使用独立测试库、配置 MySQL 和 PostgreSQL 测试连接，运行 `go test ./plugins/storage/database -run '^TestSchemaSnapshot$' -count=1 -args -update`。复核三份快照，确保没有跳过驱动。表名和所有权检查独立于模型生成。

### 验证一个新引用来源

在 `plugins/reference/testdata/guide` 放置测试来源的 Go 实现、Web 描述和选用它的产品清单。执行 `python3 scripts/check-reference-source.py`，脚本在临时目录添加该来源，验证搜索、去重、选择、固定版本读取、标签显示与物理移除。Go 测试的实际响应交给 Web 组件使用。移除后检查依赖、组件导入和真实请求集合。参见[来源扩展说明](../../plugins/reference/README.md)。

## 前端插件接口

在产品清单中选择 `web` 后，Go 侧的 [Web 插件](../../plugins/web/plugin.go) 负责交付应用。根目录 [web/](../../web/) 负责 Vue 启动、通用布局、鉴权守卫、HTTP 客户端和构建依赖。各业务插件自己管理页面、语言资源、接口调用及测试。未选择 Web 的产品生成空的浏览器注册表。

### 给插件增加页面

1. 在 `plugin.yaml` 开启 `web: true`。服务插件、节点插件、功能插件均可提供 UI。只提供后端的插件无需创建浏览器入口。
2. 在插件自己的 `web/plugin.ts` 默认导出 [defineWebPlugin](../../web/src/plugins/api/web.ts) 的结果。声明页面和导航，页面用动态导入。路由必须属于当前插件，同一菜单项用页面 ID 找到路径。
3. 在 `locales/zh-CN.json` 和 `locales/en.json` 补齐对应的 `route`、`nav` 和 `pages` 键。例如 Knowledge 页面使用 `pages.knowledge.find`。若使用未注册的顶层分组，Web 构建会指出对应的文件和分组。加入目标产品，执行 `go run ./cmd/gen-plugins`。生成器会检查每个入选入口和部件文件。
4. 在 `web/` 运行 `npm run lint`、`npm test` 和 `npm run build`。构建前在无 DOM 环境组装真实注册表，检查菜单目标、翻译和 Tailwind 范围。Vite 再检查所有输出块的模块路径，包括懒加载代码。

以 [Artifact](../../plugins/artifact/web/plugin.ts) 的列表页为例，以下节选只展示页面和菜单。实际插件还负责会话面板、预览与嵌入页。

```ts
import { defineWebPlugin } from '@/plugins/api/web'

export default defineWebPlugin({
  pages: [{
    id: 'artifact.artifacts', name: 'artifacts', path: '/artifacts',
    titleKey: 'route.artifacts', layout: 'settings',
    load: () => import('./views/ArtifactsView.vue'),
  }],
  menus: [{
    id: 'artifact.artifacts.settings', page: 'artifact.artifacts', target: 'settings',
    labelKey: 'nav.artifacts', icon: 'artifact', order: 60,
  }],
})
```

### 浏览器依赖和生命周期

[生成表](../../web/src/plugins/registry.generated.ts) 只导入选中的入口和 `web/parts/<name>.ts`。产品选择变化后重新生成、构建并部署。页面延迟加载，注册声明不执行网络请求。新增页面无需改动宿主路由表、设置菜单或一个全局业务客户端。

- `provides`、`requires` 描述浏览器强依赖。比如 Conversation 提供 `conversation.panel`，Artifact 向该位置贡献面板。引用的 artifact 来源需要 `artifact.preview`。缺少能力、重复提供和依赖环会阻止构建。可选界面从 `getFeatures()` 读取已选能力，缺失时保留普通文本、附件名称和基础预览。
- [注册器](../../web/src/plugins/api/registry.ts) 校验页面、标准化路径、导航目标和贡献 ID。导航和面板按顺序值与 ID 排列。只有已审核的登录和嵌入页面允许公开布局。服务器继续独立校验权限。
- [应用启动](../../web/src/main.ts) 按依赖顺序执行 `activate(scope)`。监听器和请求使用 `scope.signal`，其他资源通过 `scope.onDispose(fn)` 登记。失败和卸载先取消请求，再逆序清理。同一应用内切换会话、关闭面板和卸载组件时，面板的请求另行取消。
- 前端代码可导入 `@/plugins/api`、`@/components/ui` 和其他入选插件显式公开的 `@plugins/<name>/web/contracts/`。避免从可选插件静态导入类型或实现。删除可选目录后依赖方仍应编译。

| 接口 | 用途 |
| --- | --- |
| `registry.registerReference(feature)` | 提供 `@ 引用` 的选择器、标签和来源 |
| `registry.registerConversationWidget('toolbar', widget)` | 在对话工具栏加入组件。`surfaces` 选择出现的界面，`order` 决定与核心按钮的先后，`bindings(context)` 从宿主上下文生成组件属性，返回 `undefined` 时不显示 |
| `ConversationWidgetContext` | 宿主通过 `surface` 指定会话界面，通过 `workspace.target` 传入会话 ID 和可选的轮次 ID |
| `featureHttp.request` | 带核心凭据与错误处理的 API 请求 |
| `renderMarkdown`、`codeHighlighter` | 核心的 Markdown 渲染和代码高亮，插件共用同一份依赖 |
| `ApiSchemas` | 各插件 `openapi/components/` 汇总生成的结构类型，发布构建使用入选产品的契约 |

引用组件的宿主在 `plugins/conversation/web/components/conversation/`，交互实现在 `plugins/reference/web/`。宿主通过插件注册表选择组件。

| 宿主 | 插件实现 | 关闭引用插件时 |
| --- | --- | --- |
| `ReferencePickerHost.vue` | `ReferencePicker.vue` | 不显示选择器 |
| `ReferenceChipHost.vue` | `ReferenceChip.vue` | 保留消息中的 `@标签` 文字 |
| `ComposerReferenceChipsHost.vue` | `ComposerReferenceChips.vue` | 保留默认插槽中的输入框 |

插件使用 `web/package.json` 和同一份锁文件。共享的第三方依赖由 Web 工程解析。插件的前端单测放在插件自己的 `web/` 目录中，以 `.test.ts` 结尾，随前端测试一起运行。

### 宿主和插件提供的界面位置

插件用 `widgets` 声明组件。宿主提供 `shell.overlay`、`shell.sidebar`、`shell.status`、`shell.leading` 和 `shell.trailing`。登录和嵌入的独立页面不挂载主界面组件。退出登录后，宿主调用各插件的 `onSignOut` 清理本地会话内容。

插件也可以在 `provides` 声明自己的位置。例如 Identity 提供 `identity.resources`，设置页读取 `getFeatures().widgets('identity.resources')`。Sandbox 在该位置提供容量用量组件。该组件随页面启动和停止轮询。未选中位置的提供者时，注册器会报告缺失依赖。位置名称、组件 ID、依赖环和排序由注册表统一校验。

### 接口与产品裁剪

[HTTP 公共契约](../../plugins/http/openapi/) 定义文档框架。业务插件在 `openapi/paths/` 与 `openapi/components/` 声明操作和类型。[聚合器](../../internal/openapi/) 合并选中操作，递归保留有引用的组件。重复操作和悬空引用会阻止构建。运行 `npm --prefix web run gen:openapi` 刷新完整开发类型。发布构建从产品的 `openapi.json` 生成类型。历史消息的读取类型可以覆盖其他产品，发送时按当前产品过滤不可用来源。

[构建脚本](../../scripts/build-profile.py) 在私有副本中物理删除未选插件和子功能，并核对删除前后的清单、契约和实际模块。输出目录必须是新目录。以下两种组合都保留 Web，后一种还保留会话引用和 Page Harness。

```sh
python3 scripts/build-profile.py web-without-artifact --output /tmp/grasp-chat --verify --smoke
python3 scripts/build-profile.py web-without-artifact-with-reference --output /tmp/grasp-chat-ref --verify --smoke
```

### 注册可选的产物预览器

在插件的 `plugin.yaml` 声明依赖 `artifact`，在 `web/plugin.ts` 声明浏览器能力并注册异步入口。下面的插件只在用户打开图表时才下载编辑器。

```ts
export default defineWebPlugin({
  requires: ['artifact.preview'],
  register(registry) {
    registry.registerArtifactPreview({
      id: 'diagram.canvas',
      extensions: ['.draw'],
      mimeTypes: ['application/x-diagram'],
      priority: 10,
      load: () => import('./Canvas.vue'),
    })
  },
})
```

扩展名和 MIME 类型忽略大小写。文件名可匹配多段后缀。也可以提供同步的 `match(file)`。任意条件成立就匹配，优先级高的先试，同分按 ID 升序。没有匹配或模块加载失败时回到内置预览。插件负责处理自身读取和渲染错误。

组件接收 [ArtifactPreviewContext](../../web/src/plugins/api/artifact.ts)。使用带版本的 `source` 和当前身份读取文件。消息附件、分享、引用和历史版本只读。保存时使用产物所属会话的 `sessionId`，从编辑开始时的 `file` 取得 ID 和版本。同组聊天可以互相读取产物，读取地址中的会话可能与所属会话不同。插件的保存路由仍须按所属会话独立鉴权。预览隐藏时 `active` 为假，卸载时需要释放挂载的资源。

使用 React 的插件可以在异步组件内部引入 `.tsx`，显式导入 React，在 Vue 卸载时调用 `root.unmount()`。插件的类型检查、测试、覆盖率和导入边界检查包含 TSX。构建会检查实际产物，拒绝入口静态加载 React 或引入未选插件。

[Excalidraw 插件](../../plugins/excalidraw/README.md) 演示了从注册到条件写入的完整流程。若依赖包按文件名动态请求字体，可以在插件 `web/fonts.json` 指定相对于 `web/node_modules` 的 `directory`。开发服务器和生产包只为入选插件提供该目录下的 WOFF2 文件，地址为 `/assets/<插件名>/fonts/`。

### 在 IDE 中开发插件

用 IDE 打开仓库根目录，在 `web/` 下执行 `npm ci`。编辑 Vue 组件时启用 Vue 语言支持。若编辑器在安装依赖前已打开，可以重启 TypeScript 和 Vue 语言服务。

[插件 TypeScript 项目](../../plugins/tsconfig.json) 继承 [Web 配置](../../web/tsconfig.json)，自动包含 `plugins/*/web/` 下的 `.ts`、`.vue` 和测试。`@/` 指向 `web/src/`，`@plugins/` 指向 `plugins/`，Vue 和测试依赖来自 `web/node_modules/`。新增插件无需单独安装依赖或复制配置。

在 `web/` 执行 `npm run check:plugins` 可检查工作区里所有插件的前端源码，包括当前产品未选择的插件。`npm run lint` 也会执行这项检查。产品构建继续按生成的注册表选择前端入口。

## 验证插件的加入与移除

[产品构建工作流](../../.github/workflows/ci.yml)在四种标准产品之外，独立构建并启动两种去掉 Page Harness 的测试组合。[只含 Core 的组合](../../cmd/gen-plugins/testdata/core-only.yaml)同时移除 Web，[保留 Web 的组合](../../cmd/gen-plugins/testdata/without-page-harness.yaml)还关闭了 Redis 与 GitHub 引用来源。启动测试核对预览页和工具栏资源是否随选择变化。

涉及插件、装配、协议或 Web 注册的变更还会在完整产品任务中运行[增删验证](../../cmd/gen-plugins/testdata/knowledge-example/verify.sh)。脚本从 Git 跟踪的文件复制一份独立工作区，安装 Knowledge，确认 HTTP 和 MCP 复用同一个数据库服务，构建页面，然后物理删除源码并核对产品清单、OpenAPI、SQLite 快照和 Web 产物。新增的文件需先纳入 Git 跟踪。

```bash
bash cmd/gen-plugins/testdata/knowledge-example/verify.sh
python3 scripts/build-profile.py without-page-harness --output "$(mktemp -d)/product" --verify --smoke
```
