# 2026-11-30（Steer 图片缩略显示并加「引导」角标）

- **日期** 2026-11-30
- **范围** `web/src/components/run/AgentSteerBubble.{vue,test.ts}`。
- **做了什么** Steer 图片改用共享 `ChatImageThumb`（previewable、contain、最高 192px），点击打开 `ChatImagePreviewModal`，嵌入页有 `EMBED_IMAGE_PREVIEW_KEY` 时交给页面级预览。每张图片左上角叠「引导」角标，文字气泡左上边框压同样的角标，替代原先正文前的灰色前缀。只有图片时不再渲染文字气泡。图片组和气泡放进同一个容器，`agent-timeline-steer` 移到容器上，纯图片 Steer 也能被时间线顺序测试找到。Markdown 内嵌图片最高也改为 12rem。
- **为什么** Steer 气泡自写 `<img>`，只限高 240px，宽幅截图会铺满对话列且不能放大；占位文案剥掉后文字气泡仍无条件渲染，纯图片 Steer 下面多出一个只写着「引导」的空气泡。需求与计划来自 run-2782f408 的澄清产物。
- **如何验证** `AgentSteerBubble.test.ts` 覆盖纯图片、图文角标、预览弹窗与嵌入页预览、URL 去重与过滤、Markdown；`AgentTimeline.test.ts`、`PublicGateApprovalView.test.ts` 回归通过。`npm run lint`、`npx vue-tsc --noEmit` 通过。用临时 Vite 页面挂载 `AgentTimeline`，在浅色和深色主题下截图确认：1400×700 截图显示为 384×192，角标清晰，点击打开预览。
