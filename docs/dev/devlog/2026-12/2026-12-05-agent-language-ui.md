# 2026-12-05（Agent 与工作流语言设置界面）

- 日期为 2026-12-05。
- 范围涵盖 `web/src/components/agent/AgentLanguageSelect.vue`、`AgentMetaPanel.vue`、`AgentCreateWizard.vue`、`web/src/components/workflow/WorkflowLanguageSetting.vue`、`web/src/views/WorkflowEditorView.vue`、`web/src/components/run/NodeOutputPanel.vue`、`web/src/components/sandbox/SandboxInfoButton.vue`、`web/src/lib/workflow/agentLanguage.ts` 和 `web/src/lib/shared/locale.ts`。
- Agent Studio 的设置页和新建向导选择 Agent 语言；向导默认取当前界面语言，已有 Agent 未设置时显示为中文。工作流编辑器「详情」抽屉选择 Agent 语言或「跟随各 Agent」，随图保存；工作流语言覆盖某些 Agent 时列出它们，因为这些 Agent 工作区里的文件仍是原语言。Run 的 Agent 节点和 Solo 沙箱信息只读显示冻结的语言。
- 修复：编辑器的未保存判断和本地备份恢复此前不包含工作流语言，只改语言时既不提示保存，恢复备份也会丢失语言。
- 语言名称以各自的语言显示（`LANGUAGE_NAMES`），界面语言切换、预览页对话的语言行和 Agent 语言选择共用这一份。
- 验证：选择组件的「跟随各 Agent」与空值互转、覆盖提示、向导默认语言与创建请求、节点与会话的语言显示，以及编辑器加载英文工作流、改为跟随后显示未保存并随保存提交；前端 lint、类型检查和 6,296 项测试通过。
