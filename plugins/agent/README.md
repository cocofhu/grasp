# Agent 目录与模型配置

[Agent](plugin.yaml) 负责保存 Agent 定义、解析模型绑定、管理凭据和工具授权。所有构建配置都包含它。若 Agent 在目录里可见但无法选择模型，从绑定和连接状态查起。任务开始后的执行过程见 [Agent Loop](../agent-loop/README.md)。

[Register](plugin.go) 在基础服务阶段接收上下文、[目录及登录配置](settings/settings.go)和 `storage` 能力。`Outputs` 对外提供 `agent` 服务、凭据和 `agent.catalog` 目录。设备登录由本插件创建。GitHub 登录通过 `Inputs.Config.GitHubOAuthClientID()` 读取当前客户端 ID，Codex 登录使用启动配置。Projects 只声明自己需要的 Git 凭据接口，Agent Loop 通过目录查询和解析模型。

## 服务如何装配

[New](service.go) 从 Storage 取得共享数据库，创建模型配置与凭据服务，并检查凭据所需的密钥。接着用 `cfg.ProfilesRoot` 和 `cfg.SharedAgentRoot` 打开 Agent 目录及共享定义。OpenCode 的目录地址来自 `cfg.OpenCodeCatalogURL`。

- [目录](catalog/MODULE.md) 接收工具授权校验与模型解析函数，保存 Agent 时检查配置引用。
- [模型配置](modelconfig/MODULE.md) 解析连接、工具与模型选择。凭据删除通过 [生命周期模块](lifecycle/MODULE.md) 协调依赖该凭据的连接。
- Projects 使用 `ResolveGitValue` 解析仓库凭据，沙箱通过 `ResolveModelBinding` 解析执行所需的模型。调用方按需使用这些能力。

## 修改工具或引导流程

工具授权目录由构建清单生成，入口在 [api/grants](api/grants/)。新增工具时修改提供工具的插件及其清单。首次模型选择与初始化见 [引导模块](onboarding/MODULE.md)。

## 验证

在仓库根目录验证修改共享工作区配置时，单个 Agent 的模型绑定保持不变。

```bash
go test ./plugins/agent/catalog -run '^TestAgentBindingIsIndependentOfSharedWorkspace$' -count=1
```
