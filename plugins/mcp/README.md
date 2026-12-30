# MCP 工具宿主

[MCP](plugin.yaml) 为所有构建配置提供工具发现、会话授权和调用入口。业务插件提供工具描述与实现，MCP 负责将调用交给当前会话有权使用的工具。

[Register](plugin.go) 在节点装配时创建 MCP 宿主。项目扩展注册后，`Connect` 直接绑定 Agent Loop 的 `SessionSource`。会话授权在工具调用时重新读取，缺少来源或重复绑定均使启动失败。`Inputs.Audit` 通过 `identity.audit` 接收审计记录接口。`Outputs.Host` 供项目装配使用。插件通过 `env.OnStart` 启动工具流计时器并返回停止函数。节点退出或后续启动失败时，宿主统一回收计时器。

## 一个工具如何进入列表

1. 提供方在自己的 `plugin.yaml` 中声明工具名、分组与预设，在 `tools.Bind` 返回对应实现。可参考[会话工具](../conversation/tools/tools.go)。
2. `gen-plugins` 生成[工具绑定表](host/tools_gen.go)。节点先构造传输对象。项目插件注册后，[生成的装配代码](../../cmd/grasp/plugins_gen.go) 通过 `Host.ToolInputs()` 取得当前产品的输入结构，填入各提供方的依赖，再调用 `InstallTools`。[注册逻辑](host/module.go) 核对数量、名称和顺序，整批成功才发布。就绪前返回 503，重复安装返回错误。[Preview 工具](../preview/tools/tools.go) 通过 `preview.set-preview` 接收应用登记操作。[Artifact 工具](../artifact/tools/tools.go) 直接接收插件提供的存储和交付服务。
3. [宿主](host/host.go) 根据会话绑定和授权判断工具是否可用。[HTTP 传输](host/http.go) 的计时任务由插件在节点启动和关闭时管理。

工具处理函数接收请求的 `context.Context` 和 `tool.Invocation`。取消请求会中止提交前的工作。`send_message` 提交成功后，侧聊从自己的持久队列中处理消息。调用方丢失响应时，应使用原来的 `requestId` 和参数重试。

## 排查工具不可见

先查所选产品中有没有提供该工具的插件，再查[列表逻辑](host/listed.go)和会话授权。注册成功后还要验证直接调用时的授权检查。新增工具时同步维护提供方和[工具契约](api/SEAM.md)，重新运行生成器，保留生成文件可重建。

## 传输契约和提示

[OpenAPI](openapi/paths/mcp.yaml) 描述会话级 MCP 入口，相关请求与响应结构在 [components](openapi/components/)。工具名、参数和授权由工具注册流程决定。新增工具时先检查所属插件的清单及实现，只有传输协议发生变化时才需要调整 MCP 的 HTTP 契约。

[Runner 入口](../http/router/runner.go)只接受按轮授权的工具列表、调用和已授权的引用下载。Chat 配置只保存本地 stdio 命令。Server 从与摘要匹配的轮次授权取得会话，校验 URL、Chat 和 Worker 代次后，按本轮有效授权列出和调用已安装的工具。`ask_question` 和 `ask_form` 将选择题和表单写入本轮助手回复。用户提交答案后，助手在下一轮继续。主会话可创建、列出侧聊并发送或读取文字。侧聊只能列出自己和主会话，并读取主会话已发布的文字。诊断授权不能用于此入口。

MCP 没有独立页面。面向调用方的服务端提示在 [messages](messages/)，浏览器授权界面显示的工具名称和说明由各工具提供者在自己的 `locales/` 中维护。

## 边界与评审

区分产品包含的工具、当前会话可发现的工具和本次获准的调用。宿主负责协议、授权和审计，工具提供方负责参数语义与业务操作。新工具优先注入所需能力。验证发现和调用两条路径，确认未获授权时业务写入不会发生。

## 验证

在仓库根目录验证拥有历史记录授权的会话能发现 `get_history`，未授权的会话看不到该工具。

```bash
go test ./plugins/mcp/host -run '^TestHistoryDiscoveryFollowsGrants$' -count=1
```
