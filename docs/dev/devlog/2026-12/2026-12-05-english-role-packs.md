# 2026-12-05（英文平台规则、技能与角色包）

- 日期为 2026-12-05。
- 范围涵盖 `server/internal/sandbox/skills_embed/en/`、`sandbox/confighome.go`、`services/team_embed/*/workspace.en/` 与 `agents/*/workspace.en/`、`services/team_embed.go`、`onboarding.go`、`onboarding_names.go`、`runtime/acp_config.go`、`services/sandbox_*.go`，以及仓库根 `AGENTS.md` 的两处说明。
- 平台规则 `base.md`（原有一条“全程使用简体中文回复”）、`grasp-tool.md`、`git` 与 `live-variants` 技能及 12 篇动作参考都有英文版，位于 `skills_embed/en/` 下相同的相对路径。`ConfigHomeSpec.Language` 选择版本；工作流节点用 `req.Language`，Solo 新建、切换路由、恢复和重连都用会话冻结的 Agent 语言。澄清 Agent 删除“完成标记”一节时按语言匹配标题。
- 四个内置角色包新增 `workspace.en/`。从模板新建 Agent 时按 Agent 语言选择（不支持的语言先报语言错误）；新手引导创建的 Agent（含 Solo）语言取向导语言。工作区文件在新建时复制，此后归用户所有，修改 Agent 语言不会覆盖。
- 修复英文计划契约让 Agent 写 “Not applicable”、而校验只认 `N/A` 的不一致；英文文字引用界面标签时使用英文界面的实际文字（Reads、Writes、Artifacts、Settings → Repositories、Generate）。
- 测试：英文平台资产与中文的文件集合一致且不含中文；英文沙箱拿到英文规则与技能且不复制 `en/` 目录；英文角色包与中文文件集合一致且不含中文；`agents/` 与 `team_embed/` 同步（含 `workspace.en/`）；英文向导创建的 Agent 语言为 `en` 且 `AGENTS.md` 为英文。
- 验证：Go vet 与全量测试。
