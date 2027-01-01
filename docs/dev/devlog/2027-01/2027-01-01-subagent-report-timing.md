# 2027-01-01（区分子任务完成和回复送达）

- **日期**　2027-01-01
- **范围**　`sandbox-gateway/sandbox/internal/provider/codex`、`plugins/conversation/web`、`plugins/conversation/locales`、`web/src/plugins/api/shared/format.ts`、`docs/content/help/grasp-tool.md`
- **做了什么**　在会话锁内判断用量通知的归属。优先读取子回合完成记录，只有首个累计值等于单次请求用量、后续累计值没有回退时才采用通知。子任务完成后等待主回复收集正文。时间线和统计面板共用起止时间和耗时判断。
- **为什么**　恢复会话时旧通知可能与线程 ID 写入并发。首条通知可能已错过几次请求。子任务完成状态可能先于正文，工具时间也不能证明子任务已完成。
- **如何验证**　运行 Go 竞态检测，模拟恢复会话时重放用量、缺失首条通知、重复及回退通知。用 Vue 组件测试验证正文晚到、最终缺失和只有工具时间的情况，在桌面及移动浏览器检查历史回放和统计面板。
