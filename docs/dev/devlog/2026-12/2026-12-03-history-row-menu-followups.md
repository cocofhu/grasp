# 2026-12-03（历史执行菜单后续：过期刷新、Solo 标题上限、改名同步）

- 日期：2026-12-03
- 范围：`web/src/components/shell/SidebarWorkspaceLists.vue`、`web/src/components/shell/AppSidebarNav.vue`、`web/src/lib/solo/useSoloSessions.ts`、`web/src/locales/{zh-CN,en}/nav.json`，测试 `web/src/lib/solo/useSoloSessions.test.ts`、`web/src/components/shell/SidebarWorkspaceLists.menu.test.ts`
- 做了什么：
  - 侧栏删除运行后取消正在进行的历史列表请求，早于删除发出的轮询结果不再把这一行写回。
  - `useSoloSessions` 在刷新进行中记录本地的删除、改名和新建；刷新结果落地时删除的会话不回来，新建的保留，改名仅在快照不比本地写入新（`updatedAt`）时保留本地值，避免盖掉状态推送。
  - 新增 `SOLO_TITLE_MAX = 60`（对应 `SoloService.Rename` 的 `truncRunes(title, 60)`），「历史执行」和「正在执行」的 Solo 重命名超过 60 字时提示 `nav.soloNameTooLong`，不再提交后被静默截断；运行仍按 `RUN_TITLE_MAX = 80`。
  - 「历史执行」改名运行后同时调用 `usePendingGates().patchRunTitle`，父组件传入的 `runTitles`（来自待处理项，优先于 `run.title`）随之更新。
- 为什么：#1424 review 的后续项。
- 如何验证：`npx vitest run src/components/shell src/lib/solo src/lib/inbox src/locales`、`npm test -- --coverage`（两例与本改动无关的超时用例单独重跑通过）、`npm run lint`、`npx vue-tsc --noEmit`、`npm run build`。
