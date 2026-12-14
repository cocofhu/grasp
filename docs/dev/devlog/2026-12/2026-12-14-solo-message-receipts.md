# 2026-12-14 Solo 重复消息的发送确认和停止后的历史同步

- 日期为 2026-12-14。
- 范围包括 `server/internal/handlers/`、`server/internal/soloflow/`、`server/openapi/components.yaml`、`web/src/lib/{api,chat,inbox,solo}/`、`web/src/components/solo/SoloSessionPane.vue`、中英文文案和相关测试。
- 旧队列和补读历史都可能出现与当前草稿相同的内容。Solo 普通发送复用客户端 UUID，队列和执行事件回传 `clientMessageId`，HTTP 成功时返回服务端分配的 `userMsgId`，用于对应已有历史。未携带客户端 ID 的请求保持原有响应格式。两个 ID 用于关联消息，服务端仍为每次入队单独分配 ID。
- 兼容未携带 ID 的队列帧。仅在首次快照或历史中看到同文旧项时，保留识别后续新增队列项的能力。发送失败时恢复草稿，归属未确认时使用服务端图片，避免旧回合显示同名同大小的新附件。
- 已显示的历史在同步超时后继续保留。即使会话刚停止也会自动重试两次，连续失败时在消息区下方显示重试按钮。成功后清除提示和重试计数。
- 用模拟时钟覆盖 1.2 秒和 2.6 秒握手、补读超时和手动恢复。用 Go HTTP 与 WebSocket 契约测试检查发送、执行和重连时的 ID。移动版 Chromium 和 WebKit 在 390 × 844 视口验证旧历史补读与同文新增队列项，检查两种情形都只提交一次。
