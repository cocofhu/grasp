# Agent 目录与模型配置

[Agent](plugin.yaml) 负责保存 Agent 定义、解析模型绑定、管理凭据和工具授权。所有构建配置都包含它。若 Agent 在目录里可见但无法选择模型，从绑定和连接状态查起。任务开始后的执行过程见 [Agent Loop](../agent-loop/README.md)。

[Register](plugin.go) 在基础服务阶段接收上下文、[目录及登录配置](settings/settings.go)和 `storage` 能力。`Outputs` 对外提供 `agent` 服务、凭据和 `agent.catalog` 目录。设备登录由本插件创建。GitHub 登录通过 `Inputs.Config.GitHubOAuthClientID()` 读取当前客户端 ID，Codex 登录使用启动配置。Projects 只声明自己需要的 Git 凭据接口，Agent Loop 通过目录查询和解析模型。

[路由入口](routes/routes.go) 通过 `agent.catalog` 取得目录服务，并从 `Inputs` 直接接收 GitHub 和 Codex 设备登录服务，在已登录分组挂载[设备登录端点](credentials/httpapi/device_routes.go)。[目录请求](catalog/httpapi/) 在本插件内处理 Agent 创建、导入、保存和工作区版本操作。

## 服务如何装配

[New](service.go) 从 Storage 取得共享数据库，创建模型配置与凭据服务，并检查凭据所需的密钥。接着按数据库记录的版本从 S3 检出 Agent 目录及共享定义。OpenCode 的目录地址来自 `cfg.OpenCodeCatalogURL`。

- [目录](catalog/MODULE.md) 校验配置引用。每次编辑在独立临时目录检出当前快照，将配置、规则、工作树和 Git 历史一起发布到 S3，随后按预期版本更新数据库。并发编辑冲突时，后提交的写入方需要重新加载。服务退出时删除本机临时目录。
- [Codex 登录续期](codexlogin/MODULE.md)和设备登录共用 `codex_login` 配置。Agent 创建唯一的登录源，通过 `Outputs.Connect` 接入运行实例的通知接口并安装凭据钩子。[宿主](../../cmd/grasp/services.go)核对现有沙箱和会话引用后才启动轮询。关闭 Agent 时先等待续期和通知完成，再释放目录。
- [模型配置](modelconfig/MODULE.md) 解析连接、工具与模型选择。凭据删除通过 [生命周期模块](lifecycle/MODULE.md) 协调依赖该凭据的连接。
- Projects 使用 `ResolveGitValue` 解析仓库凭据，沙箱通过 `ResolveModelBinding` 解析执行所需的模型。调用方按需使用这些能力。

## 修改工具或引导流程

工具授权目录由构建清单生成，入口在 [api/grants](api/grants/)。新增工具时修改提供工具的插件及其清单。首次模型选择与初始化见 [引导模块](onboarding/MODULE.md)。

## 工作室与凭据页面

[浏览器入口](web/plugin.ts) 在设置菜单登记 `/agents` 和 `/settings/credentials`，分别按需加载 [Agent Studio](web/views/AgentStudioView.vue) 和[凭据页](web/views/CredentialsView.vue)。引导向导、模型绑定和仓库凭据选择器通过 [web/contracts](web/contracts/) 供其他插件使用。修改请求参数时从[客户端](web/api/)入手，跨插件调用使用[公开入口](web/contracts/client.ts)。

[OpenAPI](openapi/paths/) 按 Agent 目录、凭据、模型连接和首次引导分组。[浏览器词典](locales/) 包含工作室、引导和导航文案。服务端提示使用[消息键](messages/keys.go)，对外错误的编号与分类在 [errors.yaml](errors.yaml) 中声明。

## 边界与评审

把模型绑定、凭据可用性和工具授权的规则集中到公开能力中。运行中轮次的派发与恢复由 Agent Loop 协调。调整模型配置时，检查选用该配置的新轮次，以及已保存执行快照的旧轮次，避免二者互相覆盖。

## 验证

前端测试使用 [Web 工程](../web/README.md) 的依赖，首次运行前在仓库根目录执行 `npm --prefix web ci`。

在仓库根目录验证修改共享工作区配置时，单个 Agent 的模型绑定保持不变。

```bash
go test ./plugins/agent/catalog -run '^TestAgentBindingIsIndependentOfSharedWorkspace$' -count=1
(cd web && npm test -- ../plugins/agent/web/views)
```
