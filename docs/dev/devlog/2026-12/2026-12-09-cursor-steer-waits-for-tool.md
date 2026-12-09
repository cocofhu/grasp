# 2026-12-09（Cursor 的立即引导等当前工具调用结束再送达）

- 日期：2026-12-09
- 范围：`sandbox-gateway/sandbox/internal/provider/cursorsdk/`
- 做了什么：`session.Steer` 在有工具调用未结束时先等待，全部结束后再把输入交给 Cursor；回合在工具调用中结束时交回输入（`ErrSteerDeclined`），平台随后把它作为下一轮运行。假 bridge 增加「工具运行中」与「工具不结束」两种回合，steer 在工具运行中到达时按 Cursor 的方式把工具移到后台。
- 为什么：`@cursor/sdk` 1.4.2 的本地 Agent 在工具调用（如长 shell 命令）进行中收到注入时，会把该调用移到后台并告诉模型「用户把它移到了后台」，模型随即放弃这条命令的结果、提前收尾，后台进程的输出不再回到对话。用户看到的是 steer 之后会话像丢了一样。原注释假设 Cursor 会等工具调用结束再送达，与实际不符。
- 如何验证：`go test ./internal/provider/cursorsdk/`；新增的两条测试在改动前失败。用真实 SDK（`claude-opus-5-5`）在 `sleep 30` 运行第 5 秒 steer：改动前工具立即被标记完成、回复说没等到结果；改动后 steer 在命令结束后送达，回复同时含 `first-done` 与 `steered-ok`。
