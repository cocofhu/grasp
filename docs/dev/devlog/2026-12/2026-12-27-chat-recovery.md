# 2026-12-27（聊天接管后保留已显示的前文）

- 日期：2026-12-27
- 范围：`plugins/conversation/web/`、`plugins/conversation/README.md`、`web/e2e/conversation-recovery.spec.ts`、`CHANGELOG.md`
- 做了什么：普通页和嵌入页按消息号及连续的轮内序号接收增量，遇到缺口从已处理的会话位置重订。用对应轮次的历史终态收敛临时回复，隔离旧轮取消回执。断线期间保留已有内容，通过会话详情判断何时补读历史。
- 为什么：Server 接管同一 Worker 后只会续传余下事件。清空前文会让已显示的 `Hello` 只剩 `, world`。反复握手失败也曾让页面误报准备状态并重复下载整页历史。
- 如何验证：运行会话同步、取消、聊天和面板的 Vitest 测试，覆盖 12,026 帧长轮。用 Playwright 的 `conversation-recovery.spec.ts` 在普通和嵌入两个标签核对不断线接管、断线续传、刷新和同文两次发送。另用独立 PostgreSQL、Redis 和测试对象存储验证 Go 双副本接管与长轮持久化。
