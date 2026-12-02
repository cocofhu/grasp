# 2026-12-02（浏览器 MCP 操作的标签页切到前台）

- 日期：2026-12-02
- 范围：`sandbox-gateway/sandbox/{cmd/desktop,internal/desktop}/browser_mcp*.go`、`sandbox-gateway/sandbox/cmd/desktop/main*.go`、`server/internal/sandbox/{browser_mcp.go,browser_mcp_test.go,confighome.go}`、`server/internal/runtime/acp_config.go`、`server/internal/services/mcp_presets.go`、`sandbox-gateway/sandbox/{README.md,docs/PROTOCOL.md}`。
- 做了什么：
  - `grasp-desktop browser-mcp [--check] [-- cmd args...]`：stdio 代理，启动 chrome-devtools-mcp（默认）并转发 JSON-RPC。带 `pageId` 的工具调用换到另一页时，先注入 `select_page {pageId, bringToFront: true}`，等它返回再转发原调用；注入请求的 id 以 `grasp-front-` 开头，响应不转给 Agent，超时 5 秒后照常转发。`select_page` 未写 `bringToFront` 时补成 `true`；`new_page`、`close_page` 后重新确认前台页。用户接管桌面（`ControlStore` 为 `user`）期间不注入、不改写。`--check` 只返回 0，供启动脚本判断运行时包是否支持。
  - server：`sandbox.FollowBrowserMCP` 在 `BuildConfigHome`（`mcp.json`、`opencode.json`、Codex `config.toml`）和 `runtime.MCPServersJSON`（ACP 会话）两个出口，把名为 `chrome-devtools` 或命令为 `chrome-devtools-mcp` 的 stdio 条目改成 `/bin/sh -c <launch> grasp-browser-mcp <原命令> <原参数>`。脚本先跑 `grasp-desktop browser-mcp --check`，通过则 `exec` 代理，否则直接 `exec` 原命令。Agent 配置里保存的条目不变，存量工作区也生效。`GraspDesktopBin` 移到 `sandbox` 包，`services` 引用它。
- 为什么：chrome-devtools-mcp 1.14.0 默认开启 `pageIdRouting`，页面类工具必须带 `pageId`，可直接操作后台标签页；`select_page` 只有带 `bringToFront` 才切前台。Agent 因此常在用户看不到的标签页里操作，用户在桌面上看到的画面不动。上游没有自动切前台的选项，只能在 Grasp 侧代理。
- 如何验证：
  - 复现：在 E2B 云桌面上用 chrome-devtools MCP 开两个页面，`select_page` 切到第一个并 `navigate_page`，桌面截图始终是第二个页面；带 `bringToFront: true` 后切换正常。
  - 真实环境：新构建的 `grasp-desktop browser-mcp -- chrome-devtools-mcp --browser-url=http://127.0.0.1:9222` 接桌面 Chrome，对后台页 `navigate_page` 后桌面截图切到该页，注入的响应没有到达客户端，进程正常退出。启动脚本两条分支都实测：新 `grasp-desktop` 下 MCP 的父进程是 `grasp-desktop`；沙箱里旧运行时包的 `grasp-desktop browser-mcp --check` 返回 2，脚本直接运行原命令。
  - 单测：代理覆盖切页注入、同页不重复、`select_page` 默认值与显式 `false`、`new_page`/`close_page` 重置、注入失败和超时后重试、迟到响应丢弃、用户接管、非 tools/call 与畸形消息透传、读写错误、取消；`cmd/desktop` 覆盖 `--check`、透传、子进程退出码、启动失败。server 覆盖改写规则、不重复包装、不改输入、回退脚本参数完整，以及 `mcp.json`、`opencode.json`、`config.toml`、ACP `mcpServers` 四处输出。
  - 门禁：golangci-lint v2.12（sandbox、server 改动包 0 issues）、`go vet ./...`（两模块）、`gen-configdoc -check`、`cover-check-sandbox.sh 90`（97.3%）、`cover-check-server.sh 90`（90.2%）、`go test -race`（desktop 包）。`services` 的 `TestTeamBootstrap_CreatesRoster`、`TestCreateAgentFromTemplate_Conflict` 在 `-count=2` 下失败，`main` 上同样失败，与本改动无关。
- 未做：chrome-devtools-mcp 未加 `--no-page-id-routing`，保持按页路由。已在运行、运行时包尚未更新的沙箱走回退分支，行为与之前相同，推送新运行时包后生效。
