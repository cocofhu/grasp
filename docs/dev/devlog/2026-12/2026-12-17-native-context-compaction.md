# 2026-12-17（原生上下文压缩）

- 范围包括 `sandbox-gateway/sandbox/internal/{handler,service,provider}`、`server/internal/{sandboxgw,sandboxops,solo,soloflow}`、`web/src` 和中英文 Solo 指南。
- Solo 原先会在下一轮重启工具并注入历史摘录。保留该兼容路径，为支持压缩的会话增加可选 `Compactor` 接口和独立 `compact` 控制帧。沙箱控制台复用同一执行器。启动沙箱后端时可用 `GRASP_DISABLE_NATIVE_COMPACTION` 列出停用的工具 ID，多个 ID 用逗号分隔，`*` 关闭所有原生路径。
- Codex 要求同线程的压缩事件与成功轮次。OpenCode 等待压缩和空闲信号，必要时查询本次新增的摘要。Claude Code 和 CodeBuddy 单独恢复原会话，要求手动压缩分界和成功结果。本地 Cursor 使用 `agent.summarize()` 并核对摘要和运行结果。未验证结构化终态的 ACP 工具继续使用摘录。
- 手动压缩复用现有队列。先保存系统消息，以操作 ID 和会话代次防止重复执行及跨会话投递。结果只记录状态和工具提供的计数。断线后按操作 ID 回放，缺少完成证据时显示待确认。历史摘录在后续一轮成功后结算，旧消息仍兼容原有显示方式。
- 使用 Go 测试覆盖乱序事件、重复请求、取消、断线回放、缺失终态、空会话和连续命令。前端通过 `SoloSessionPane.test.ts` 检查后续成功回复不会覆盖失败状态。另用隔离的 OpenCode 进程与 DeepSeek 实测写入随机标记、生成摘要、原会话追问。Cursor 使用本地 SDK 测试替身，未验证厂商账号。
