# 2026-12-01（拖拽会话和产物到输入框即可引用）

- 日期：2026-12-01
- 范围：`server/internal/services/solo_reference.go`、`server/internal/services/solo_reference_artifact.go`、`server/internal/handlers/run_references_test.go`、`web/src/lib/solo/referenceDrag.ts`、`web/src/lib/solo/useReferenceComposer.ts`、`web/src/lib/solo/referenceTokens.ts`、`web/src/components/chat/AttachmentDropZone.vue`、`web/src/components/ui/ParagraphInput.vue`，四个输入框（`ChatComposer`、`DashboardView`、`ClarifyChat`、`ReviewComposer`），以及拖拽来源（`SidebarWorkspaceLists`、`AppSidebarNav`、`SoloSessionList`、`ArtifactFileAttachments`、`ArtifactList`、`ReferenceChip`）
- 做了什么：
  - 服务端：`ReferenceInput` 新增可选的 `revision`。`prepareArtifactReference` 在发送时校验这个版本（当前版本或 `artifact_versions` 里存在的版本），并写进 `Anchor`。不传时仍固定当前版本；版本不存在返回 `reference_not_found`，负数返回 `reference_target_invalid`。
  - 前端：拖拽数据使用自定义类型 `application/x-grasp-reference`，纯文本兜底只放标题，不放 URL。`AttachmentDropZone` 通过 `acceptReference` 接收引用，新增 `noFiles`，让纯文本的 `ParagraphInput` 只拒绝文件、不拒绝引用。`useReferenceComposer.insert` 在光标处插入引用，并返回没插入的原因。`blockedReferenceDrop` 负责挡掉引用当前会话，以及只允许 GitHub 的场景里出现的工作区引用。原来 7 处手写的 `{ kind, target }` 统一改为 `toReferenceInput`，这样才能把 `revision` 带上去。
  - 拖拽来源：侧边栏和列表里的会话行；消息里的产物卡片和产物列表行，带上显示的版本；已发送消息的引用标签，产物沿用服务端固定的 `anchor`。
- 为什么：拖拽比 `@` 搜索更直接。如果不带版本，旧版本的产物卡片拖进来，实际会被解析成最新版本，和用户看到的不一致。
- 取舍：
  - 工作流运行记录没有对应的引用类型，这次不开放拖拽。
  - 触屏上不支持 HTML5 拖放，手机端继续使用 `@`。
  - textarea 拿不到松手位置对应的字符位置，所以引用插在当前光标处。
  - 把已发送的消息恢复到输入框（`load`）时，产物仍按当前版本重新解析，行为和以前一样。
  - `insert` 不走 `applyEdit` 的文本比较：新的 `@label` 紧贴在另一个 `@` 引用前面时，比较结果有歧义，会误删已有引用。
- 如何验证：`go test ./internal/services/ ./internal/handlers/ -run Reference`，`go vet`；`npm run lint`，`npx vue-tsc --noEmit`，`npm test -- --coverage`，`npm run build`。新增 `referenceDrag.test.ts`、`useReferenceComposer.test.ts`、`ReferenceChip.test.ts`，并补充 `AttachmentDropZone`、`ArtifactFileAttachments`、`ArtifactList` 和 `referenceTokens` 的用例。Playwright 新增 `e2e/reference-drag.spec.ts`（已加入 `test:e2e:ci`）：在真实 Chromium 里用原生 HTML5 拖拽，把产物卡片和会话标签拖进 `ClarifyChat`，验证引用插在光标处、重复拖入有提示、拖到上方时显示“松开以引用”，以及发出的引用带有 `revision`。
