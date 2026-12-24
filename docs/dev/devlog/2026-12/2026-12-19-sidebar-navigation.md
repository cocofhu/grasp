# 2026-12-19（统一工作区侧栏图标和选中状态）

- **日期**　2026-12-19
- **范围**　`web/src/data/sidebarNav.ts`、`web/src/components/shell/AppSidebar*.vue`、`web/src/components/folders/Folder{Tree,Branch}.vue`、`web/src/views/DashboardView.test.ts`、`web/e2e/{folders,workspace}.spec.ts`
- **改动**　桌面导航条、侧栏和移动抽屉共用首页图标。文件夹和 Git 子工作区用箭头表示展开方向，当前工作区只强调图标。会话用气泡标识，悬停可查看完整标题和工具名。
- **原因**　同一个首页入口原先显示两种图标。文件夹卡片与会话选中底色同时出现，容易误判当前页面。小尺寸的 OpenCode 标志也容易被误认为缺字。
- **验证**　在 `web` 下运行 `npm run lint`、`npm test -- src/views/DashboardView.test.ts src/data/sidebarNav.test.ts src/components/shell/AppSidebar.test.ts src/components/shell/AppShell.test.ts src/components/ui/Icon.test.ts src/components/solo/SoloModelSelect.test.ts` 和 `npm run build`。用 Playwright 运行 `folders.spec.ts`、`workspace.spec.ts` 和 `desktop-sidebar-hide.spec.ts`，检查两种主题下的展开、收起、页面切换及移动抽屉。
