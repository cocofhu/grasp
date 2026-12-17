# 2026-12-14 Solo 历史消息、发送回执与实时队列的合并

- 日期为 2026-12-14。
- 范围包括 `web/src/lib/solo/`、`web/LIB_DOMAIN_MAP.json`、`web/src/components/solo/SoloSessionPane.vue`、`web/e2e/mobile-browser-contract.spec.ts`、`server/internal/soloflow/session/` 和 `server/internal/handlers/solo_socket_contract_test.go`。
- 首次请求失败时，握手可能等到已经结束的请求。订阅现在等待当前读取，包括自动和手动重试。会话状态变化时补读历史，避免旧响应遮住已经保存的回复。
- 将历史校验、发送关联、正文和队列合并集中到 `soloMessageSync.ts`。历史行和本地占位指向同一次发送时合并，保留图片预览、服务端引用和实时输出。完整回复可以替换未执行的空占位。只有服务端确认的活动回合才有 `confirmedActiveId`。
- 普通 Solo 订阅首帧声明 `echoesClientMessageId`。客户端以发送 UUID 和服务端消息 ID 关联回执，避免把共享预览中的同文消息当成发送成功。未声明能力的旧服务端仍兼容内容匹配，无法可靠区分同时到达的匿名同文消息。
- 仅当排队回执之后的队列和随后读取的历史均未找到消息时清理残留项。发送失败只恢复未编辑的输入框。结果未知时不自动重发，60 秒内收到匹配的回执可以撤掉误报和未修改的恢复草稿。
- 用单元测试覆盖自动及手动重试和历史、HTTP、WebSocket 的六种到达顺序。用真实 Go 队列、HTTP 和 WebSocket 验证新旧请求、重连和共享预览。移动版 Chromium 与 WebKit 使用可控制时序的模拟接口验证弱网、跨标签页撤销、迟到回执、重连及切换会话。工作流停止逻辑只做了隔离验证，未合并工作流分支。
