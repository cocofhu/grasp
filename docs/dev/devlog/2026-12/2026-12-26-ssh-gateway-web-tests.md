# 2026-12-26 SSH 网关的 Web 测试独立装配插件

- **日期**　2026-12-26
- **范围**　`plugins/ssh-gateway/web/SSHGatewayWidgets.test.ts`、`plugins/identity/web/views/SSHKeysView.test.ts` 和 `plugins/sandbox/web/components/sandbox/SandboxInfoButton.test.ts`。
- **原因**　Vitest 会发现源码树中的所有插件测试。产品清单移除网关时，生成的注册表和页面文案都不包含网关。仅模拟状态响应无法让通用页面加载这些控件。
- **改动**　网关测试用实际的 Identity 和 Sandbox 注册项装配 SSH 插件与中文文案，通过公钥页和沙箱工具栏验证提示、连接数和本地 IDE 操作。通用测试验证无网关时仍可增删公钥、重试加载、唤醒沙箱并使用浏览器 IDE，且不会查询网关状态或显示专用控件。
- **验证**　在两份完整源码中分别检查 `profiles/full.yaml` 的生成结果和按 `internal/buildmanifest/testdata/web-without-extensions.yaml` 重新生成的清单。修订前，后者的两个通用组件测试文件共失败 5 项。修订后，两种组合在 `web` 下运行 `npm test -- --maxWorkers=2 SSHKeysView SandboxInfoButton SSHGatewayWidgets useSSHGateway sshConnect sshClient product.test.ts sandboxDisplayState` 均通过 47 项测试。
