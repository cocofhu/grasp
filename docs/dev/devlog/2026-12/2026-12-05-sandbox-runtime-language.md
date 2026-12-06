# 2026-12-05（沙箱运行时按 Agent 语言写文字）

- 日期为 2026-12-05。
- 范围涵盖 `sandbox-gateway/sandbox`（新增 `internal/i18n`，以及 `acp`、`desktop`、`handler`、`provider/*`、`service`、`router`、`logging`、`cmd/backend`），`server/internal/sandbox/manager.go`、`server/internal/runtime/acp_sandbox.go`、`server/internal/services/sandbox_agent_spec.go`。
- 起因：用真实 DeepSeek 模型做英文回归时，英文澄清节点的失败原因是「(Clarification reply failed: 与 Agent 的通信已结束（stdout 已关闭），请重新连接。)」。沙箱运行时（服务端下发的运行时包）还有约 360 处中文：每轮提示词的框架（「此前对话（节选）」「本轮用户消息」、浏览器上传说明）、附件说明、看门狗续跑提示、`/skill` 等命令提示、桌面 MCP 的工具说明与结果、各编码工具的失败原因，以及日志。
- 语言来源：`sandbox.Spec` 增加 `Language`，`Manager.Create` 写入 `GRASP_AGENT_LANGUAGE`（取值 `zh-CN` / `en`）。节点沙箱取节点冻结的语言，Solo 沙箱取会话语言，其余取 Agent 语言。这个变量不放进 `Spec.Env`，不改变规格指纹，已有沙箱不会因升级被重建；升级前创建的沙箱没有这个变量，保持中文。
- 运行时新增 `internal/i18n`：中英两份 fmt 格式目录，中文条目逐字保留原文。`T(key, args...)` 渲染，`F(key)` 供 `fmt.Errorf` 包装 `%w`，`All(key)` 供识别两种语言的文字。测试要求两份目录的键相同、格式动词顺序一致、英文条目没有中文。
- 日志与命令行帮助直接改为英文（运维文字，与服务端一致）；日志级别判断从「失败」「超时」改为 `fail`、`timeout`。
- Codex 登录失效：运行时英文文字与服务端 `runtime.codex_login_rejected` 的英文条目逐字相同，服务端照常识别为登录失效（新增用例）。服务端识别旧运行时中文文字的常量保留，白名单原因相应更新。
- 守卫：运行时新增 `internal/i18n/guard_test.go`，非测试代码中的中文字面量只允许出现在目录文件，以及逐条写明原因的识别常量（Codex 旧记录短语、Kimi 接口的中文报错）；失效条目同样报错。
- 未处理：沙箱内调试用的 AgentChat 网页（`sandbox-gateway/sandbox/web`）仍是中文界面，它不经 Grasp 展示给用户。
- 验证：运行时模块 vet、golangci-lint 与全量测试（在干净环境下运行，本机自身是 Grasp 沙箱，会向测试泄漏 `CONFIG_ROOT` 等变量）；服务端全量测试；再用真实 DeepSeek 模型复跑中英回归，结果见 `2026-12-05-bilingual-real-model-regression.md`。
