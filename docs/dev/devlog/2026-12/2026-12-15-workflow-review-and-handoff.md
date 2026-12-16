# 2026-12-15 保留评审失败结论与交接中的草稿

- 日期为 2026-12-15。
- 范围包括 `server/internal/engine/internal/sessionexec`、`server/internal/handlers`、`web/src/components/run/RunWorkflowConversation.vue`、`web/src/lib/solo/useSoloChat.ts` 及相关测试。
- 主回合缺少有效的 `node_complete` 时，先检查已有的评审和测试结论。缺少主产物时也检查补充回合的失败结论。成功的补充不能代替主产物或完成标记。保留手动停止和未派发时的原有处理。
- 工作流交接时暂停发送并保留草稿，提交时绑定已就绪的访问。授权之后访问发生变化时，两个回复入口都返回 HTTP 409。普通 Solo 仍可按原方式发送。
- 之前催补可能让同次访问中的通过版本覆盖失败版本；交接期间也可能发出缺少访问 ID 的请求。
- 通过默认图和 SQLite 核对回退次数与复验访问，验证等待手动重试和提交中发生切换的行为。相关 Go 用例连续通过三次。Vitest 覆盖发送和取消，桌面 Chromium 验证交接前后草稿及请求头。
