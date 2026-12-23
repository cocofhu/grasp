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
plugins/<name>/                   每个插件的 README.md、清单、实现与测试
internal/                         共享数据类型、配置、生成器支持和工程检查
architecture.json                 全局分层、共享包、跨模块事务及扩展点
web/                              前端应用、公共组件和测试
sandbox-gateway/                  独立发布的 Runner、Runtime 和连接协议
```

根模块覆盖 Grasp 应用。网关、沙箱内部程序和连接协议有独立的构建、镜像和测试流程。目录中的一个 Go 包只要承担了具体职责就有保留价值，只有文档的空业务包无需存在。`plugin.yaml` 描述可编译的功能和构造依赖。插件目录下的 `architecture.json` 记录模块职责、允许的依赖和 HTTP 路由前缀，供开发检查和覆盖率统计使用。

模块的 `dir` 相对当前清单目录解析，子包归最近的模块。只有归属不同的包才需要写入 `packages`，例外仅对该包生效。比如 `plugins/conversation/queue` 下新增的存储子包自动归入 `turnqueue`。各表的归属取自插件注册的 Schema，检查时还会核对模型定义所在的包。裁剪构建只装配入选插件，仓库级检查仍覆盖全部模块。

## 插件目录

每个含 `plugin.yaml` 的插件根目录都应有一份 `README.md`，与清单和代码一起维护。说明插件的职责和启用范围、依赖从哪里来、提供哪些能力、配置或启停时要注意什么，并给出从仓库根目录可运行的验证命令。详细的表归属、模块边界和扩展契约可链接到相应的 `MODULE.md` 或 `SEAM.md`。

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
| [http](../../plugins/http/README.md) | HTTP 路由、中间件与 WebSocket |
| [mcp](../../plugins/mcp/README.md) | 会话授权、工具发现与调用 |
| [web](../../plugins/web/README.md) | 浏览器入口、静态文件与前端路由 |

## 选定产品

| Profile | 插件数 | MCP 工具绑定 | Web | 引用来源 | 工作区改动 | Redis 支持 |
| --- | ---: | ---: | --- | --- | --- | --- |
| full | 14 | 15 | 有 | 会话、产物、GitHub | 有 | 可选 |
| headless | 13 | 15 | 无 | 会话、产物、GitHub | 有 | 可选 |
| development | 13 | 15 | 有 | 会话、产物 | 有 | 无 |
| minimal | 9 | 6 | 无 | 无 | 无 | 无 |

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
3. 服务使用构造参数。下游声明自己需要的窄接口，生成器传入具体服务，由 Go 编译器核对参数次序、接口与生命周期。可选能力缺席时传入空值，调用方保留完整的基础路径。
4. 可裁剪功能可以向宿主提供类型槽。槽由契约包声明，宿主或插件只能提供一次。插件注册时取得依赖，启动时冻结贡献。资源由成功获取它的步骤释放，失败时逆序回收。停止时先关接纳入口，排空后台工作和通知订阅，最后关闭存储。
5. 产品标识由插件名、版本、部分来源、路由、工具及能力等声明计算。数据库另外核验实际表结构。修改会改变节点协作语义的行为时应更新版本。相同声明不能证明二进制完全相同，部署仍需核对发布文件摘要。

| 清单项 | 用法 |
| --- | --- |
| `exports` / `requires` | 发布命名能力并声明必需能力。在服务构造器中按清单顺序注入服务实例。 |
| `optional` | 可选服务。缺席时仍能启动。例如会话只依赖通知接口，未启用 Redis 时按游标轮询。 |
| `imports` / `public` | 直接引用另一个插件的公开包。导入关系参与排序，不额外增加构造参数。目标必须公开对应的子包。 |
| `service` / `inputs` / `ownsResources` | 生成 `New` 调用、外部参数结构与 `Close` 回收。只注册路由或纯函数的插件无需空实现。 |
| `extension` / `parts` | 加载功能入口及选定来源。Go 和 Web 由同一选择产生。 |
| `schemas` / `seeds` | 由数据所有者提供模型与首次初始化函数。Storage 按驱动执行建库并校验快照。 |
| `tools` / `routes` / `mount` | 生成工具、授权清单和 HTTP 挂载表。对应的路由实现、说明和测试随插件维护。 |
| `shared` | 逐包声明生产代码实际引用的共享包。跨插件引用必须通过 `imports` 和对方的 `public` 校验。 |
| `provides` | 声明插件实现的扩展点，由全局清单核对提供者。 |

遇到依赖环，先区分构造依赖和消费端接口。由调用方定义接口，在组合根把提供者传进去。两个方向都需要同一数据结构时，将稳定的数据结构放入共同的协议包。MCP 和预览共用 `internal/models/preview`，工具绑定则由生成器汇总。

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

在 `plugins/example` 定义 `Service` 和 `New(ctx context.Context, cfg *config.Config, storage Storage) (*Service, error)`。本包的 `Storage` 接口只暴露使用的方法。将插件加入需要它的产品，在消费者声明 `requires`。独立插件只给自身增加注册、实现和测试，跨域编排交给组合根。CI 要同时检查完整构建和移除该可选能力后的构建。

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
