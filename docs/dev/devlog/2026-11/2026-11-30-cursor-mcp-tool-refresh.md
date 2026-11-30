# 2026-11-30（MCP 工具列表变化后重启只在启动时读工具的 Agent）

- **日期** 2026-11-30
- **范围** `server/internal/{sandbox,runtime}`、`sandbox-gateway/sandbox/internal/{handler,provider,provider/cursorsdk,service}`。
- **做了什么** 由服务端宣告工具列表版本，沙箱据此决定是否重启：
  - 服务端：`ACPClient.WithToolsGeneration` 在 `connect` 和每个 `chat` 帧带上 `mcpToolsGeneration`，取值是 `mcp.Host.ToolsListGeneration(runID)`。运行时原来在 6 处重复 `WithSession` + `WithIdleTimeoutFunc`，现在统一走 `acpProvider.runSession`，同时接上版本号。
  - 沙箱：`provider.StartupToolLoader` 让会话声明自己只在启动时读取 MCP 工具，Cursor SDK 会话实现它。handler 把帧里的版本交给 `Bridge.NoteToolsGeneration`；bridge 记下会话打开时的版本，`staleReason` 发现版本变了且会话是 `StartupToolLoader`，就沿用回合前重建的路径换掉进程并接回同一个 agent。
  - 不带版本的帧（浏览器、事件日志读取、旧服务端）不改状态；在任何宣告之前打开的会话直接采用第一次宣告的版本，不为它重启。旧沙箱运行时忽略这个新字段。
- **为什么** 澄清节点在确认前隐藏 `node_complete`，确认后通过 `notifications/tools/list_changed` 放出（#628）。`@cursor/sdk` 常驻 agent（#1326）只在 `Agent.create` / `Agent.resume` 时加载工具，不响应通知，确认后的回合仍看不到 `node_complete`，节点以「未调用 node_complete 标记完成」失败，重试也一样（run-2782f408 两次迭代）。服务端本来就知道工具列表何时变化，直接随帧告知，比沙箱每轮去探测 MCP 服务更简单，也不让沙箱向帧里给出的地址发请求。服务端仍保持确认前零可见。
- **如何验证** 服务端：`ACPClient` 测试确认 `connect` 与 `chat` 帧带上当时的版本、未配置时不带；假桥端到端测试确认澄清确认路径依次发出 `connect=0`、`chat=0`、`chat=1`。沙箱：版本变化后下一轮在接回原会话的新进程上执行；版本不变、provider 自己刷新工具、或会话在宣告前打开时不重建。服务端与沙箱的 `go vet`、`golangci-lint` v2.12 通过，沙箱 `-race` 通过；`internal/handler` 的 `TestChatsCRUD` 在 `main` 上同样失败（本机模型配置），与本改动无关。
