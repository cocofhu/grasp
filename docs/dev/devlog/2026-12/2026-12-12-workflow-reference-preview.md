# 2026-12-12 工作流会话复用引用文件预览测试

- 日期：2026-12-12
- 范围：web/e2e/reference-drag-main.ts、web/src/components/run/WorkflowReferencePreview.test.ts
- 做了什么：同步 #1737，让拖放夹具通过 ChatUserMessage 展示行内引用，通过 ReferenceChip 展示独立附件。把针对独立附件的新版断言放到运行页沿用的引用组件上。
- 为什么：S11 已移除 ClarifyChat。新运行页和 Solo 都用这两个组件显示附件。刷新同一版本时预览应保持打开，更换产物或版本时应关闭。
- 如何验证：运行受影响的 Vitest 测试和原有 reference-drag.spec.ts，检查固定版本、窄屏关闭、焦点、拖放与重复引用。另运行 gate、ci-web 和 ci-docs。
