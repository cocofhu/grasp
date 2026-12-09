# 2026-12-09 三个服务端偶发测试的时序修正

- 日期：2026-12-09
- 范围：`server/internal/engine/{conversation_chain_review_test.go,takeover_test.go,pending_auto_test.go}`、`sandbox-gateway/gateway/internal/driver/e2b/driver_test.go`。只改测试。
- 做了什么：
  - `TestReview850ChainTakeoverLoop`（#1586）：用不启动调度器的引擎排队 Run，订阅事件后再启动调度器，订阅一定早于首节点进入。原来允许缺少 `input#1` 的分支删除，`node_enter` 列表要求完整的五项，紧跟 trace enter 的断言不变。`setupTakeoverEngine` 拆出不启动的 `newTakeoverEngine`，其他调用方不变。
  - `TestConfirmNotesPendingAutoBeforeReplyReturns`（#1673）：强制确认前等待 Run 进入 `waiting_human`，与同目录其他安装 `reactHold` 的用例一致；轮询期间确认提前返回时直接报告错误。
  - E2B 生命周期夹具（#1598）：`lifecycleOptions` 的启动截止时间由 1 秒改为 1 分钟。测试启动截止的用例仍由测试自己让上下文过期。
- 为什么：
  - #1586：先 `StartRun` 再订阅时，订阅可能落在 `input#1` 的 trace enter 与 `node_enter` 之间，收到的 `node_enter` 前面没有 trace。
  - #1673：`waitReactPause` 只等对话行出现，节点首轮回复可能还未发出，此时安装的 `reactHold` 拦住首轮回复，确认一直等待会话就绪直到超时。
  - #1598：`Create` 整体运行在启动截止时间内，`-race` 下的繁忙执行机可能在 1 秒内还没走到就绪，单次 GET 报 `context deadline exceeded`。已有两个用例为同一原因把它调到 5 秒；这些用例都不测试启动超时。
- 如何验证：`TestReview850ChainTakeoverLoop` `-race -count=50` 通过；pending auto 用例只加诊断的版本 `-race -cpu 1,2,4 -count=300` 复现 1 次，修复后 `-count=600`（1,800 次）全部通过；`e2b` 包 `-race` 全量通过；engine 包 `-race` 全量、`go vet`、`golangci-lint` 通过。#1483 在 `-race -cpu 1,2` 下 800 次未复现，这次不改。
