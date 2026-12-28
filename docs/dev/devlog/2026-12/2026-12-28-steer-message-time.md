# 2026-12-28 在引导消息上显示独立时间

- 范围包括 `sandbox-gateway/sandbox/internal/service`、`plugins/sandbox/gateway/acp`、`plugins/conversation/records/api/message`、`plugins/conversation/web` 和 `web` 的共享类型与浏览器测试。
- Runner 在收到引导时记录 UTC 时间，Agent 接受后将它写入 `user_steer.createdAt`。Agent 可能要等工具运行完才接收引导，同一轮也可能有多条引导，所以每条都保留自己的到达时间。
- 实时事件、历史回放和聚合时间线都保留该字段。普通用户消息与引导消息共用 `ChatUserTurn` 的时间校验、本地时间、完整日期提示和复制操作。历史事件缺少有效时间时省略时间，纯图片消息可显示时间并隐藏复制按钮。
- Go 测试核对记录时机和聚合结果。前端测试覆盖多条引导、旧消息和回放，Chromium 在上海时区核对流式及折叠后的时间、触屏显示和剪贴板内容。
