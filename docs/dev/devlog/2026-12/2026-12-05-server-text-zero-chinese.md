# 2026-12-05（服务端文字全部进目录，守卫改为零中文加白名单）

- 日期为 2026-12-05。
- 范围涵盖 `runtime`、`sandbox`、`models`、`nodereg`、`gateshare`、`mcp`、`chatcmd`、`crypto`、`auth`、`router`、`handlers`、`apperr`、`prompts`（新增 `graph.json`、`share.json`、`crypto.json`，扩充 `runtime.json`、`turn.json`、`command.json`、`mcp.json`），`i18nguard`，以及 web 的错误翻译、关机提示和运行失败横幅。
- 读者语言：网页请求带 `Accept-Language: <界面语言>`。`writeErrorStatus` 对不带码、但能自我本地化的错误按请求语言渲染；`apperr.Error.Response(l)` 按请求语言渲染消息和参数：带码的嵌套原因渲染为 `{code, message, params}`，能自我本地化的参数渲染为对应语言的文字（`apperr.Param` 不再提前固定为英文）。WebSocket 拒绝帧同样处理。
- 运行时错误以目录错误形式产生，`Error()` 为默认语言（供日志和旧断言使用）；写进记录时由引擎或服务按节点、会话语言渲染（`prompts.Message`），走接口时按请求语言渲染。只走接口的错误（Codex 登录文件校验、Live 重复操作）注册错误码。
- Codex 登录失效：`ErrCodexLoginRejected` 改为目录错误，`CodexLoginRejected(detail)` 附带 CLI 原文；沙箱网关是单独部署的组件，其中文文案只用于识别。`IsCodexAuthRejectionText` 识别各语言目录文案、网关文案和 CLI 短语，引擎的不重试判断和运行详情的 `failureNeedsCredentials` 都基于它，前端不再匹配中文短语。
- `ACPClient` 的回合中断原因、`ExitError` 和节点超时按语言渲染；`InstallLiveGuard` 与 `prepareLiveTurn` 接收节点语言，钩子提示和自动提交信息经 `sandbox.ShellQuote` 写入脚本。
- 预览页的页面控制脚本（`web/src/pagecontrol`）对自己的结果返回 `code` + `params`，服务端按 Agent 语言写进 `page_*` 工具结果；旧版沙箱网关注入的旧脚本仍返回文字，服务端照常透传。三份打包产物已重新生成。
- 删除死代码：`nodereg` 的节点与产物中文名称（前端一直用自己的文案）、`common.apiErrors` 旧映射及 `apiErrorText` 的旧查找分支（对应的码要么已注册，要么已无产生方）。
- `i18nguard` 改为：非测试代码中的中文字符串字面量一律报错，除非所在文件或顶层声明列在 `allowlist.json` 中并写明原因；不再匹配任何字面量的白名单条目也会报错。白名单目前只有双语数据、旧记录与网关文案的识别常量、存储键和跨包测试数据。
- 验证：Go vet、golangci-lint、全量 Go 测试、web 类型检查、eslint 与 vitest。
