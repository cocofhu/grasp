# 2026-12-05（语言配置评审加固）

- 日期为 2026-12-05。
- 范围涵盖 `server/internal/lang`、`prompts`、`apperr`、`services`（`language.go`、`preview.go`、`agent.go`、`workflow.go`）、`handlers`、`mcp/rpc.go`、`cmd/server/mcp_wiring.go`，以及 web 的 `lib/shared/i18n.ts`、`lib/api`、`lib/inbox`。
- 不支持的语言值统一回退：`lang.OrDefault` 和 `lang.Resolve` 把空值和任何不支持的值（例如手改的 `agent.json` 里的 `fr`）都解析为默认语言。此前这类值会被冻结进 Run，导致目录渲染出键名、沙箱去找不存在的 `skills_embed/fr`，`stripOutcomeRuleSection` 用空标题匹配到开头而截掉整份 `grasp-tool.md`。
- 合并重复逻辑：`PreviewService.SandboxAgentLanguage` 与 `SandboxService.rowLanguage` 各自实现了一遍「沙箱服务的 Agent 语言」，且对无节点的共享沙箱和非 Agent 节点结论不同。现统一为 `sandboxLanguage` 和 `soloSessionLanguage`。`prompts.Localized` 与 `apperr.localized` 合并为 `lang.Localized`。各处兜底语言统一写 `lang.Default`。
- 语言校验错误带码：`agent_language_invalid`、`workflow_language_invalid`（参数 `language`），由浏览器按界面语言显示。哨兵错误 `ErrInvalidAgentLanguage`、`ErrInvalidWorkflowLanguage` 仍可用 `errors.Is` 判断；处理器里为它们单独映射 400 的分支已删除。
- MCP 调用记录（节点轨迹）的截断说明按节点语言写入，不再固定为中文。
- web：`req()` 原先先写 `headers`、后展开 `init`，调用方传了 `headers`（如 `If-Match`）就会把整个对象换掉，`Content-Type` 和 `Accept-Language` 一起丢失。现改为合并。新增 `acceptLanguage()`，直接调用 `fetch` 的 Agent 导入导出、产物打包与删除、节点沙箱，以及公开复审页、预览分享和嵌入会话的请求都带上界面语言。
- 验证：Go vet、golangci-lint、全量 Go 测试、`gen-errcodes -check`、`gen-configdoc -check`、web 类型检查、eslint 与全量 vitest。
