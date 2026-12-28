# 2026-12-28 在聊天中区分同一版本的多次交付

- 日期为 2026-12-28。
- 范围为 `plugins/artifact`、`plugins/conversation`、`plugins/agent-loop/execution/session`、`web` 和 `sandbox-gateway/sandbox/internal/projectchat`。
- 同一轮中两个操作可以发送相同版本，说明也可能完全相同。实时消息先前按产物和版本合并，刷新后才看到第二份。现在从交付回执复用不透明的 `deliveryId`，在工具回复、实时事件和历史附件中保持一致，无需新建数据库列。
- 时间线按交付标识合并。重连时先按历史顺序补齐，再保留快照之后到达的附件。没有标识的旧附件仍可显示。网格和缩略图仍按产物与版本复用。
- 仅在发送的相对路径开头允许一个 `./`。其余部分继续检查工作区边界和链接，保留对目录跳转的拒绝。
- 运行 `TestPeerArtifactStreamsOnceBeforeCompletion`、`TestIsolatedRunnerSendArtifact` 和会话同步、附件组件回归。隔离会话中先登记 v1 和 v2，下一轮用两个操作号各发送一次 v1 并分别重试。说明不同和相同时均得到两条回执、两帧和一条含两个附件的消息。有头 Chromium 在 1280、390 和 320 像素宽度下核对实时显示、断线补齐、刷新及预览。窄屏下两个附件上下排列。
