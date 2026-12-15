# 2026-12-15（Claude Code 和 CodeBuddy 通过导入加载 AGENTS.md）

- 日期：2026-12-15
- 范围：`server/internal/sandboxgw/confighome/agents_import.go`、`confighome/confighome.go`、`server/internal/clicatalog/backend.go`、`server/internal/runtime/acp_config.go`、`server/internal/sandboxops/config_home.go`，以及对应测试
- 做了什么：#1759 的第一步。`ConfigHomeSpec` 新增 `MemoryFile`，由 `clicatalog.MemoryFile` 按编码工具给出（Claude Code 为 `CLAUDE.md`，CodeBuddy 为 `CODEBUDDY.md`，其他工具为空），工作流节点（`acp_config.go`）和 Solo 启动与重连（`residentConfigHome.spec()`）都从这里取值。配置目录组装完成后，如果存在 `AGENTS.md`，就在该文件末尾加一行 `@AGENTS.md`：没有这个文件时新建；Agent 自己写了这个文件时保留原内容；已有这一行时不重复添加。没有 `AGENTS.md` 时不做任何改动。
- 为什么：Claude Code 和 CodeBuddy 只读取用户级的 `CLAUDE.md` / `CODEBUDDY.md`，不读取用户级 `AGENTS.md`。Grasp 把 Agent 文件树复制进它们的配置目录，内置角色包和自定义 Agent 写在 `AGENTS.md` 里的职责说明因此从未进入上下文。`@` 导入是两个工具官方支持的方式，由 CLI 在发送请求前展开；相比硬链接，它能和 Agent 自己的 `CLAUDE.md` 共存，也不依赖配置目录复制、同步时的链接语义。
- 如何验证：
  - `TestMemoryFileOnlyForToolsWithoutUserAgentsMD` 断言只有 Claude Code 和 CodeBuddy 有对应文件名。
  - `TestMemoryFileImportsAgentsMD` 覆盖 Agent 与共享目录提供的 `AGENTS.md`、保留 Agent 自己的 `CLAUDE.md`（含 CRLF）、已有导入行、没有 `AGENTS.md`、其他工具；`TestMemoryFileRejectsPaths` 拒绝路径形式的文件名。
  - `TestWorkflowConfigHomeImportsAgentsMD`（工作流节点）和 `TestResidentConfigHomeImportsAgentsMD`（Solo 启动与重连）分别对 Claude Code、CodeBuddy 和一个不需要导入的工具断言结果。临时去掉两处调用点的 `MemoryFile` 时这两个测试失败。
  - 用本分支的 `BuildConfigHome` 生成配置目录，让 Claude Code 2.1.332 和 CodeBuddy 2.188.0 连接只记录请求体的模拟模型服务，分别以平台模式（直接读 `~/.claude` / `~/.codebuddy`）和连接模式（按 `modelconnection.isolatedConfig` 建软链接目录，并加 `--setting-sources user`）启动：首个请求里出现 `AGENTS.md` 内容且只出现一次，Agent 自己的 `CLAUDE.md` 内容也在，请求中没有工具调用；去掉导入文件的对照组里没有 `AGENTS.md` 内容。
  - 未覆盖：没有在真实 Grasp 沙箱里启动会话。
