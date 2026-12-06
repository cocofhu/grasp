# 2026-12-05（服务层接口错误改为错误码）

- 日期为 2026-12-05。
- 范围涵盖 `services` 中工作流、导入、Agent ZIP、工作区 Agent 包、工作区变量、凭据、SSH 公钥、环境变量密钥、新手引导、设置与审计，`handlers` 的错误写出，`apperr`、`prompts`（新增 `workflow.json`），以及 web 的请求客户端、错误参数处理、设置、审计和模板选择。
- 被 `errors.Is` 依赖的导出哨兵保留，类型改为 `*apperr.Error`；带参数的改为构造函数；只剩 handler 用来挑状态码的哨兵（`ErrWorkflowRepo`、`ErrSecretEnvKey`、`ErrWorkspaceFileTooLarge` 以及工作区包的几个）和 `SSHKeyError` 类型已删除。
- handler 的 125 处 `c.JSON(status, gin.H{"error": err.Error()})` 统一改为 `writeErrorStatus` / `writeError`：不带码的错误输出不变，带码的错误输出错误码并采用自身状态。各处按错误类型挑状态码的 `switch` 只保留不带码的错误。
- `apperr.Param` 把带码的内层原因作为 `{code, message, params}` 参数传出，前端 `errorParams` 递归翻译；数组参数统一按界面语言的分隔符连接；名为 `setting` 的参数显示为设置项名称。`prompts.APIError` 对错误参数也用它。
- web 请求客户端带 `Accept-Language: <界面语言>`；服务端用 `requestLanguage` 选择复制和导入工作流时的名称后缀。不带该请求头的调用方仍得到中文。
- 删除死字段与死回退：设置的 `label` / `unit`，模板的 `summary` 以及前端对它和 `roleLabelZh` 的回退；`OnboardingService.boundRepos` 与 `WorkflowService.boundRepos` 重复，改为复用后者。
- 审计 Run 选项改为返回 `failed` / `mcp`，由界面渲染「失败 · 含 MCP」。
- 验证：Go vet、golangci-lint、全量 Go 测试、web 类型检查与 vitest；`i18nguard` 基线 `services` 96→19。
