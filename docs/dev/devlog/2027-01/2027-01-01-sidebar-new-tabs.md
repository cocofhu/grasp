# 2027-01-01 会话侧栏支持打开多个新标签页

- 日期为 2027-01-01。
- 涉及 `plugins/conversation/web/components/conversation/SideChatTabs.vue`、`plugins/artifact/web/components/conversation/ReactArtifactStage.vue`、`plugins/artifact/web/lib/conversation/useArtifactGrid.ts` 和 `web/e2e/conversation-workspace.spec.ts`。
- 仅有「新标签页」时不显示关闭按钮，原先右侧仍沿用带关闭按钮的间距。现在按钮左右各留 10px，整块区域均可点击。
- 多个标签原先按标题长度决定宽度。现在工具、产物、搜索和侧聊标签等宽，默认 160px，空间不足时一起缩窄至 112px，之后横向滚动。标题按钮填满剩余空间，关闭按钮靠右对齐。
- `plugins/artifact/web/components/conversation/SidebarLauncher.vue` 的卡片视图按钮原先使用高低不一的仪表盘图标。现在复用 `stage-resources` 的等大四格图标，保持列表图标和视图切换逻辑不变。
- 原先用一个开关表示空白页是否打开，选取工具或产物会替换当前搜索页。现在点击已选中的「新标签页」或加号会新建一页，各页独立保留搜索词和来源筛选。点击未选中的标签会切回该页。
- 首个文件到达时，搜索会从本地过滤切换为服务端查询。以前此时会清空输入，现在只在切换会话或重置抽屉时清空搜索页。`plugins/artifact/web/components/conversation/ReactArtifactStage.test.ts` 覆盖了两个搜索页和会话切换，验证新会话不会收到旧搜索词。
- 从会话侧栏打开工具或产物时，保留原搜索页，在右侧追加标签。重复打开同一项时切回已有标签。标签按打开顺序排列，关闭当前标签后选中相邻标签。当前会话的文件更新版本时保留原位置，分享或引用的不同版本仍各有自己的标签。
- 用 Chromium 测量标签两侧留白，检查重复新建、切换、关闭、终端连接复用、来源筛选、列表和卡片打开文件，以及同名文件的版本更新。用组件测试复核产物搜索、预览和侧聊切换。
- 用 Chromium 和 WebKit 在桌面与手机宽度下测量混排的五个标签，检查等宽、横向滚动和选中标签可见性。
- 在 Chromium 和 WebKit 中检查卡片视图图标的四格尺寸与排列，并往返切换列表和卡片，核对按钮选中状态和文件布局。
