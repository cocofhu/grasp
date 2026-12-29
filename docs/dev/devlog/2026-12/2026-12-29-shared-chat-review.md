# 2026-12-29（共享会话草稿确认、恢复计量与截图清理）

- 日期：2026-12-29
- 范围：plugins/{agent-loop,conversation,projects,preview}、web、sandbox-gateway/sandbox/internal/provider/{codex,opencode}
- 做了什么：草稿保留开始编辑时的可见范围。新建工作区与会话校验 expectedShared，范围不符时返回 409，前端刷新项目并保留草稿，确认后可重新发送。侧聊继承主会话范围。Codex 在原线程恢复后未完成且无历史基线时只统计首个快照之后可核对的增量。OpenCode 复用用量账本，按原生会话保留最近 4096 个消息和步骤组合的指纹。预览回收对每个对象设置 5 秒删除超时，保留失败项并继续处理后续批次。
- 为什么：另一页的授权变化可能使草稿正文或由首行生成的工作区名称意外共享。中断恢复时旧计数和旧步骤可能再次上报。单个存储对象出错也会阻塞其他项目清理。
- 如何验证：运行会话与项目的前端测试，检查导航后保留、确认后重试和返回范围不符的场景。使用 Playwright 模拟创建工作区返回 409，验证确认前回车不会提交，确认后主动重试沿用工作区请求编号并只投递一次。运行 TestProjectChatAudiencePrecondition、TestProjectChatDraftWorkspacePrecondition、preview 包以及 Codex 和 OpenCode 包测试，覆盖丢失基线、重建进程、并发结算、跨批清理和并发重试。
