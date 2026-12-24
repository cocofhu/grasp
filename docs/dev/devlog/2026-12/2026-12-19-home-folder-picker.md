# 2026-12-19（在首页输入框内选择会话所在的文件夹）

- **日期**　2026-12-19
- **范围**　`web/src/views/DashboardView.vue`、`web/src/components/dashboard/HomeFolderPicker.vue`、`web/src/components/chat/ChatComposer.vue`、`web/src/components/solo/SoloPickerShell.vue`、`web/src/components/folders/FolderMark.vue`、`web/src/views/DashboardView.test.ts`、`web/e2e/folders.spec.ts`
- **改动**　文件夹选择器移到发送按钮旁，窄屏时与发送按钮一起换行。菜单显示会话数和搜索空状态。首页和侧栏复用同一个文件夹图标，移除旧的渐变图标。
- **原因**　原来的选择器独占输入框外的一行，容易和下方的会话列表混淆。发送前应能直接确认新会话的位置。
- **验证**　在 `web` 下运行 `npm run lint`、`npm run build`、`npm test -- src/views/DashboardView src/components/dashboard src/components/folders`。用 Playwright 的桌面、移动 Chromium 和移动 WebKit 项目运行 `e2e/folders.spec.ts`，检查长名称、搜索选择、切换草稿和发送按钮位置。
