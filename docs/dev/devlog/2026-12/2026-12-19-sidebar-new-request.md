# 2026-12-19（侧栏新需求入口）

- 日期：2026-12-19
- 范围：`web/src/components/shell/AppSidebarNav.vue`、`web/src/lib/composables/useSidebarNavigation.ts`、`web/src/views/DashboardView.vue`、`web/e2e`
- 做了什么：在桌面品牌行下方和手机抽屉首行显示铅笔图标与「新需求」。点击后聚焦首页输入框，沿用已有项目选择和草稿。没有项目时打开新建项目窗口。
- 为什么：左侧房子图标负责返回首页。用户从会话里发起新需求时还需要将光标放到输入框，进入这个操作不应提前创建会话。首页加载项目和输入框挂载可能晚于点击，所以在输入框就绪后再处理聚焦。
- 如何验证：在桌面 Chromium 和手机 Chromium、WebKit 检查当前页和跨页聚焦、草稿保留以及首次建项目时取消操作。复查浅色、深色下的图标、文字、背景和悬停位置。
