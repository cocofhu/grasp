# 2026-12-03（历史执行右键菜单补回重命名和删除）

- 日期：2026-12-03
- 范围：`web/src/components/shell/SidebarWorkspaceLists.vue`、`web/src/components/shell/SidebarWorkspaceLists.menu.test.ts`、`web/src/components/shell/SidebarWorkspaceLists.recent.test.ts`
- 做了什么：侧栏「历史执行」的工作流运行和 Solo 会话都有右键菜单（触屏长按、ContextMenu 键 / Shift+F10 同样打开）。工作流运行：工作流视图、重命名、删除；Solo 会话：重命名、删除。删除在分隔线下方、红色，确认弹窗复用运行详情和 Solo 会话页的文案，调用 `DELETE /runs/:id` 或 `DELETE /solo/sessions/:id`；成功后立即去掉这一行（列表因鼠标停留暂缓刷新时也一样），Solo 会话同时从共享会话列表移除；删除的正是当前打开的运行或会话时跳到 `/dashboard`。404 视为已删除，其他错误留在弹窗里显示。重命名在行内编辑，回车或失焦保存，Esc 取消，空名和超长名不提交。
- 为什么：#1186 曾加过历史行的重命名和删除，但 #1203 把代码树回退到 de11e777（早于 #1186）且没有 cherry-pick 它，侧栏历史就此只能进详情页删除；Solo 会话行右键弹出浏览器默认菜单。后端两种删除接口一直只接受已结束的状态，历史里的每一项都可删除。
- 如何验证：`npx vitest run src/components/shell src/lib/run src/lib/solo`、`npm test -- --coverage`、`npm run lint`、`npx vue-tsc --noEmit`。
