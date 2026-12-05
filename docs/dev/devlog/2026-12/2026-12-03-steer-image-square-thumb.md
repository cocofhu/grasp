# 2026-12-03（Steer 图片改为 80px 方形缩略图）

- **日期** 2026-12-03
- **范围** `web/src/components/run/AgentSteerBubble.{vue,test.ts}`。
- **做了什么** Steer 图片的 `ChatImageThumb` 去掉 `fit="contain"`，改用默认的 cover，显示为 80×80 方形裁切，与已发送消息附件（`ChatAttachments` 的 `sent`）一致，点击仍打开预览。
- **为什么** contain 只限高 192px、宽度跟随对话列，宽幅截图（如表单截图）几乎铺满整列，和同一对话里普通消息的小方图差距很大。
- **如何验证** `AgentSteerBubble.test.ts` 新增断言缩略图带 `h-20 w-20`；`AgentSteerBubble.test.ts`、`AgentTimeline.test.ts` 通过，相关文件 ESLint 通过。
