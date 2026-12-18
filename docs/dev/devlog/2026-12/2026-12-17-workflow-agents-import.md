# 2026-12-17 工作流和 Solo 共用 AGENTS.md 导入逻辑

- 范围包括 `server/internal/sandboxops/config_home.go` 和 `server/internal/sandboxops/resident/` 下的配置目录测试。
- 5.2.0 将工作流迁到了会话执行器，移除了[原实现](2026-12-15-claude-codebuddy-agents-import.md)中单独组装工作流配置的 `acpProvider.buildConfigHome`。工作流和 Solo 现在都通过 `residentConfigHome.spec()` 选取导入文件，启动和重连沿用同一套规则。
- 将 `TestWorkflowConfigHomeImportsAgentsMD` 迁到工作流会话启动路径，用 Agent 自己的 `AGENTS.md` 验证 Claude Code、CodeBuddy 和 Cursor。配合 `TestResidentConfigHomeImportsAgentsMD` 验证 Solo 启动和重连时从共享目录导入的行为。
