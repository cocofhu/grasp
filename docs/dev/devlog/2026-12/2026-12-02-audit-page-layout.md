# 2026-12-02（审计页宽屏布局）

- 日期：2026-12-02
- 范围：`web/src/views/WorkspaceToolView.vue`、`web/src/components/workspace/WorkspaceAuditPanel.vue`。
- 做了什么：审计页（标题 + 面板）居中并限宽 1200px；按 Run 分组的组头加浅底色和展开后的分隔线；节点 ID 与显示名相同时（如 `solo`）不再重复显示；事件时间精确到秒，时间列相应加宽（宽 164px，窄容器 150px，详情缩进同步）。
- 为什么：用户反馈布局糟糕。宽屏下表格铺满内容区，时间在最左、结果在最右，中间大片空白；组头和事件行看起来一样；同一分钟内的多条调用时间完全相同，看不出先后。其他设置页（常规、凭据）本来就居中限宽 960–1080px。
- 如何验证：用 `e2e/workspace.html` 外壳 + 与反馈相同的数据（单节点 11 条 `send_file`）在 1920 与 1280 宽度下截图对比。vitest（`WorkspaceAuditPanel`、`src/views`）、`e2e/workspace-audit.spec.ts`（desktop 与 mobile-chromium-critical）、eslint、`vue-tsc --noEmit` 通过；mobile-webkit 本机未装 WebKit，未运行。
