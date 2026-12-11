# 2026-12-11（Solo 沙箱启动与重连组装同一份配置目录）

- 日期：2026-12-11
- 范围：`server/internal/sandboxops/config_home.go`、`sandboxops/launch.go`、`sandboxops/transport.go`、`sandboxops/resident/sandbox_ops_launch.go`、`sandboxops/resident/sandbox_config_home_parity_test.go`、`sandboxops/resident/testdata/sandbox_launch_specs.json`
- 做了什么：Solo 常驻沙箱的首次启动和断线重连改为共用 `residentMCP` 与 `residentConfigHome`，由同一处计算 MCP 列表和 `ConfigHomeSpec`。修复 #1724。
  - 平台注入了 `grasp-tool` 时，两条路径都写入 `rules/grasp-tool.md`，并去掉工作流专用的「完成标记（node_complete）」一节。此前启动时固定不写，重连时写入整份规则。
  - 重连时所有编码工具都传共享 Agent 目录，此前只有 DeepSeek Harness 传。
  - 重连时 MCP 按名字去重，和启动一致。
  - CodeBuddy staging 的 `settings.json` 依赖启动时的完整环境变量，重连仍不重写。重连是覆盖到已有目录上，启动时写入的文件保留。
- 为什么：两条路径各自手写组装参数，结果不一致。规则里写给 Solo 的「Solo 会话历史」一节，在新会话里到不了模型，只有重连后才出现；重连后 Solo 又会看到 Solo 中不存在的 `node_complete` 强制要求。
- 如何验证：新增 `TestReconnectRebuildsLaunchConfigHome`，在中英文下分别按启动和重连组装同一个 Agent，要求 MCP 列表与配置目录的文件、权限、内容哈希完全一致，且规则中不含 `node_complete`；临时把重连改回不传共享目录时该测试失败。新增 `TestResidentConfigHomeSkipsGraspToolRuleWithoutPlatformMCP`，确认没有平台 MCP 时不写这条规则。`TestSandboxLaunchPreparedSpec` 的快照只新增了 `rules/grasp-tool.md`，环境变量和 MCP 不变。`go vet ./...`、`go test ./...`、golangci-lint 通过。
