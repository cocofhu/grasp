# 2026-12-31（新建项目首屏和后台进度入口）

- 日期：2026-12-31
- 范围：`plugins/projects/web/components/projects/{ProjectCreate,ProjectIntro,ProjectIdentity,ProjectRepositoryRow,SpaceFields}.vue`、`plugins/projects/web/components/shell/ProjectsShell.vue`、`plugins/projects/locales`、`web/e2e/projects.spec.ts`、`docs/content/guide/workspaces.md`、`CHANGELOG.md`
- 做了什么：将图标和项目名放在同一个输入区，输入名称时小猫动笔，选中仓库时点头。仓库行支持点击名称、使用空格和回车切换，分支名在编辑时展开。把「后台继续」改为「收起到后台」，根据卡片和对话框的实际位置播放收起与恢复动画，兼顾移动端和减弱动态效果的偏好。
- 为什么：让新建项目时的必填项与可选仓库更容易区分。让用户知道收起后任务仍在继续，以及在哪里查看进度。复用同一项目管理组件以保留弹窗离场动画，只有前台创建完成才自动进入项目。
- 如何验证：运行 Web 测试、OpenAPI 检查、lint、类型检查、生产构建和文档构建。用桌面 Chromium、移动 Chromium 和移动 WebKit 验证仓库选择、分支编辑、前后台切换及草稿保留。另用空仓库列表、长名称、中英文和深浅主题检查窄屏排版。
