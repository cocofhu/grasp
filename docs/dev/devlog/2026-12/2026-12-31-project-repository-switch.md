# 2026-12-31（新建项目复用仓库开关）

- 日期：2026-12-31
- 范围：`web/src/components/ui/AppSwitchRow.vue`、`plugins/projects/web/components/projects/{SpaceFields,ProjectRepositoryBranch}.vue`、`web/e2e/projects.spec.ts`、`docs/content/guide/workspaces.md`、`CHANGELOG.md`
- 做了什么：合并项目与工作区的仓库列表，复用 `AppSwitchRow` 和 `AppSwitch`。项目的分支编辑器通过插槽显示在开关左侧，工作区仍使用双字段布局。去掉自绘方框及其事件处理。`ProjectCreate.vue` 的后台进度卡片仅截断过长的项目名，避免 WebKit 按整像素裁切操作按钮。
- 为什么：两个入口使用相同的开关、动效和键盘操作。用紧凑布局让小屏也能在同一行切换仓库和编辑分支。
- 如何验证：运行 Web 测试、类型检查、lint、生产构建和文档构建。用桌面 Chromium、移动 Chromium 和移动 WebKit 验证仓库名与开关均可切换、开关位置、分支值保留及提交内容。检查中英文窄屏、深色主题与减少动态效果。
