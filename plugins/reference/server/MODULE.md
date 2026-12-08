# @ 引用

## 职责

`reference` 属于「Solo 与会话」编排层。它为会话、工作流首页、运行对话和公开预览的输入区组织候选结果，在消息绑定时去重并限制数量，在回合开始时固定会话消息或产物版本。

[`api`](../../../server/internal/reference/api/SEAM.md) 定义来源、搜索参数、请求作用域和显示结果。[`module.go`](module.go) 显式登记五个来源。同一 GitHub 搜索 lane 返回 Issue 和 PR，Discussion 使用自己的 lane。调用方按原入口验证范围和身份，再把范围的 ID 和仓库快照传给引用模块。

## 数据和调用方

- Solo 保存会话及引用所在的消息，Run 保存运行回合的绑定。已绑定引用的读取先查接收方，再调用具体来源。Artifact 提供原记录、版本和文件读取接口。
- GitHub Issue、PR 和 Discussion 共用既有 REST/GraphQL 客户端和凭据选择。客户端缓存和限流仍跟随 SoloService。读取代码托管引用时，MCP 返回原指引，由 Agent 使用对应仓库的授权读取。
- 搜索入口返回 `conversationwire.SearchResult`。规范与前端类型来自 `server/openapi.yaml`。弹出框按前端来源表渲染标签，搜索缓存、取消、分页、计数和选取标记仍由原输入区管理。

## 验证

在 `plugins/reference/server/` 运行 `go test ./...` 验证插件契约，在核心 `server/` 运行 `go test ./internal/services ./internal/handlers ./internal/mcp/...` 验证现有入口。共享契约检查来源生命周期和委托参数。HTTP 表征与原用例覆盖不同入口的范围限制、GitHub 查询行为、读取分页、已绑定产物版本和双语提示。前端已有 Picker、剪贴板、拖放、显示和浏览器用例经过同一入口。
