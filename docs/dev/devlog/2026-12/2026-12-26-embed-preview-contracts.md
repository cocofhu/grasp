# 2026-12-26 按产品能力验证嵌入接口和直连预览提示

- 日期　2026-12-26
- 范围　#1836，`plugins/http/handlers` 的 HTTP 与 WebSocket 测试、`plugins/conversation/web/components/conversation` 的直连启动面板和 `web/src/components/shell/AppSidebar.test.ts`。
- 做了什么　完整产品沿用原有响应样本和嵌入授权、换绑断连、帧来源断言。缺少 Web 或 Page Harness 时，用真实请求核对路由器的 404 正文，普通会话仍验证模型切换、队列顺序、取消和 WebSocket 重连。侧栏测试始终验证退出操作。直连面板仅在有 `issueTicket` 回调时展示对话和取点提示。
- 为什么　最小产品保留普通会话，部分测试却依赖嵌入客户端完成队列操作。保留 Web、同时移除 Desktop Browser 和 Page Harness 时，直连面板能打开应用，但原提示让用户以为仍能附带对话。
- 如何验证　在默认产品和按 `profiles/minimal.yaml` 生成的产品中分别运行 `go test -count=1 ./plugins/http/handlers`。两组都通过了复审列出的 9 项，最小产品共通过 209 项顶层测试，另有 23 项按现有插件条件跳过。按 `internal/buildmanifest/testdata/web-without-extensions.yaml` 生成 Web 并运行 `npm test -- --maxWorkers=2`。组件测试覆盖带票据和无票据的提示及打开行为。
- 界面复验　从 `cmd/gen-plugins/testdata/without-desktop-browser.yaml` 再移除 `page-harness`，重新生成产品。在 Chromium 149 中用本地应用的直连地址挂载 `AppPreviewPanel`，面板只显示地址和“新标签打开”。点击后新标签打开原始地址，未发出 `embed-ticket` 请求。
