# 2026-12-09 产物预览卸载后取消图片读取与高度回调

- 日期：2026-12-09
- 范围：`web/src/lib/run/useArtifactPreview.ts`、`web/src/components/ui/HtmlPreview.vue` 及对应测试。
- 做了什么：图片预览为每次读取建立 `AbortController`，登录态的下载请求和公开分享的内容读取都带上 signal。新读取、切换产物和卸载时取消上一次读取，原有的代次判断保证已取消的读取不显示错误。HTML 内容适配预览保存 180ms 高度稳定回调的句柄，重新安排前和卸载时清除。
- 为什么：卸载或切换产物后，旧图片下载仍在后台跑完；HTML 预览卸载后仍执行高度回调。 [#1499](https://github.com/cocofhu/grasp/issues/1499) · [#1500](https://github.com/cocofhu/grasp/issues/1500)
- 如何验证：新增登录态卸载、公开分享卸载、切换产物三条图片用例和一条 HTML 卸载用例，修复前均失败、修复后通过。`useArtifactPreview.coverage.test.ts` 中两条参数断言补上 `AbortSignal`。`src/components/run`、`src/components/ui`、`src/lib/run`、`src/components/chat`、`src/views` 共 260 个测试文件，ESLint 与 `vue-tsc` 通过。
