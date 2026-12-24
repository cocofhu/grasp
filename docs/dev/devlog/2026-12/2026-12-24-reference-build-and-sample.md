# 2026-12-24 引用搜索裁剪和示例验收

- 日期为 2026-12-24。
- 涉及 `plugins/{agent-loop,reference,conversation,code-hosting,sandbox}`、`internal/plugintest` 和 `cmd/gen-plugins/testdata/knowledge-example`。
- 常驻服务公开搜索方法时，即使未启用引用插件，链接器仍会保留相应实现。
- Agent Loop 保留会话归属和启动仓库范围的解析。Reference 在注册时将范围检查和选中的搜索来源绑定，范围检查失败时不会调用来源。Code Hosting 只在 GitHub 来源装配时构造仓库凭据选择器。
- Knowledge 示例先注入测试会话，再连接和启动服务，保证 MCP 在连接阶段拿到正确的会话。覆盖 HTTP 与 MCP 共享服务和未授权请求不增加计数。
- 通过 `TestReferenceSearchUsesProjectScopesBeforeSource` 检查来源调用顺序，使用 `scripts/build-profile.py minimal --smoke` 验证构建和启动，使用示例目录的 `verify.sh` 检查安装和删除。
