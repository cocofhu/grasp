# 2026-12-11（Solo 沙箱启动与重连组装同一份配置目录）

- 日期：2026-12-11
- 范围：`server/internal/sandboxops/config_home.go`、`sandboxops/launch.go`、`sandboxops/transport.go`、`sandboxops/resident/sandbox_ops_launch.go`、`sandboxgw/confighome/confighome.go`、`sandboxgw/confighome/config_rules/workflow-history.zh-CN.txt`，以及对应测试和 `sandboxops/resident/testdata/sandbox_launch_specs.json`
- 做了什么：Solo 常驻沙箱的首次启动和断线重连改为共用 `residentMCP` 与 `residentConfigHome`，由同一处计算 MCP 列表和 `ConfigHomeSpec`。修复 #1724。
  - 平台注入了 `grasp-tool` 时，两条路径都写入 `rules/grasp-tool.md`。Solo 版本去掉「完成标记（node_complete）」一节，以及指向 `list_run_history` / `get_history_detail` 的一句（新增 `ConfigHomeSpec.OmitWorkflowHistoryRule`）。这三个工具都只在工作流中提供。工作流节点的规则不变。此前 Solo 启动时固定不写这条规则，重连时写入整份规则。
  - 重连时所有编码工具都传共享 Agent 目录，此前只有 DeepSeek Harness 传。MCP 按名字去重，和启动一致。
  - 启动时从平台与 Agent 环境变量、凭据绑定到模型绑定的计算抽成 `Launcher.routeEnv` / `boundEnv`。重连通过 `Launcher.ConfigHomeSettings` 用同一段代码重新算出 CodeBuddy staging 的 `settings.json` 覆盖项。算不出来时跳过本次同步，容器内已生效的配置保持不变。
- 为什么：两条路径各自手写组装参数，结果不一致。规则里写给 Solo 的「Solo 会话历史」一节，在新会话里到不了模型；重连后 Solo 又会看到 Solo 中不存在的工具。重连拷贝共享目录后，若不带上启动时的 staging 覆盖项，共享目录中未合并的 `settings.json` 会覆盖容器内的有效配置（评审在 `fee5707` 上发现）。
- 如何验证：
  - `TestReconnectRebuildsLaunchConfigHome`：中英文下分别按启动和重连组装同一个 Agent，要求 MCP 列表与配置目录的文件、权限、内容哈希完全一致，且 Solo 规则中不出现 `node_complete`、`list_run_history`、`get_history_detail`。临时把重连改回不传共享目录时失败。
  - `TestReconnectKeepsCodeBuddyStagingSettings`：CodeBuddy staging、`public` 站点的平台模型组，共享目录带普通 `settings.json`。要求重连与启动的 `settings.json` 一致，并保留 `envRouteMode`、`endpoint` 与共享值。临时去掉重连的覆盖项时失败，结果与评审描述一致。
  - `TestWorkflowHistoryRuleStripsOnlyForSolo` 守住中英文规则里仍有这句话；另有重连覆盖项解析失败时不生成目录、非 CodeBuddy 无覆盖项的单元测试。
  - `TestSandboxLaunchPreparedSpec` 快照中环境变量、来源标记和 MCP 不变，只有 Solo 的 `rules/grasp-tool.md` 新增并去掉上述内容。
  - `go vet ./...`、`go test ./...`、golangci-lint、复杂度棘轮、模块覆盖率下限与服务端覆盖率门禁通过。
