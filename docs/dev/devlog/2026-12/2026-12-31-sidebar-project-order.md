# 2026-12-31 将「项目」移至「用量统计」上方

- 日期为 2026-12-31。
- 改动涉及 `plugins/projects/web/plugin.ts`、`web/src/data/sidebarNav.test.ts`、`web/src/components/shell/AppSidebar.test.ts` 和 `CHANGELOG.md`。
- 将项目菜单的排序值从 25 调整为 15，排在首页（10）和用量统计（20）之间。
- 桌面侧栏和移动端抽屉共用菜单顺序，让用户在两个入口都能先看到「项目」。
- 导航和侧栏测试覆盖中英文标签、链接顺序、选中状态和设置页的返回入口。用 Playwright 在桌面和 390 像素宽的手机视图中分别点击「项目」和「用量统计」，确认打开对应页面。
