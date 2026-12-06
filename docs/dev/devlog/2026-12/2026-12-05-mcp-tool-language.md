# 2026-12-05（MCP 工具按调用方 Agent 的语言列出和返回）

- 日期为 2026-12-05。
- 范围涵盖 `server/internal/mcp`（工具定义、各工具返回与错误、执行历史、预览、页面操作、Live 工具）、`mcp/structured`、`mcp/mermaidvalidate`、`nodereg/verdict.go`、`engine/node_agent.go`、`engine/review.go`、`engine/gate_artifact.go`、`engine/run_artifact.go`，新增 `prompts/error.go` 和 `prompts/locales/<lang>/{tool_spec,mcp,product,markdown,verdict,engine}.json`。
- 工具定义：四组工具（产物、文件、页面、Live）的 272 条说明移入 `tool_spec.json`，`tools/list` 按 `Host.ActiveLanguage` 渲染。迁移用 AST 定位全部含中文的字符串表达式，按快照路径生成键并原位替换；迁移前对原代码录制 `mcp/testdata/tool_schemas/zh-CN.json`，迁移后逐字节一致；另有测试要求中英两份除 `description` 外结构完全相同。
- 工具返回与错误：新增 `prompts.Error`（目录错误）。`Error()` 渲染中文，日志、存储记录和现有接口返回不变；工具处理函数用 `prompts.Message` 按调用方语言渲染，参数里的错误和实现了 `Text(lang.Tag)` 的值（如下游节点列表 `models.HandoffTargets`）递归按同一语言渲染；`errors.Is` / `errors.As` 仍能穿透包装。产物校验错误在英文中同样以字段路径开头，`artifactErrorField` 照常提取出错字段。
- 产物 Markdown 渲染、verdict 原因和复审开场改为按写入节点的语言生成（存入节点 outputs，既显示也会插值到下游提示词）；人工编辑产物的 `Rendered` 改为方法，由引擎按写入节点语言调用。`PreflightIncomplete` 改为返回目录错误。
- 中文逐字不变：每批迁移都由脚本生成差分测试，用相同样例参数对比原格式串（`fmt.Sprintf` / `fmt.Errorf`）与新中文模板，共覆盖 300 余处调用点；原有直接断言中文消息的测试全部保留通过。端到端测试让英文 Agent 依次经历权限拒绝、参数错误、产物校验失败和成功返回，断言没有任何中文；把语言换成中文时该测试会报出 18 处中文，确认能发现问题。
- 未处理：审计摘要（`audit_summary.go`，管理端审计记录）、人工编辑产物接口的错误（界面）、`DefaultOutcomeValidator` 的消息（引擎落库）保持中文。
- 验证：Go vet 与全量测试，golangci-lint 0 问题；`i18nguard` 基线 `mcp` 534→46、`mcp/structured` 135→1、`mcp/mermaidvalidate` 2→0。
