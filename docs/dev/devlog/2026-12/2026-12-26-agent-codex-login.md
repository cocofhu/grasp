# 2026-12-26 Agent 管理 Codex 登录续期

- 日期为 2026-12-26。
- 范围包括 `plugins/agent/codexlogin`、`plugins/agent/settings`、`plugins/agent-loop`、`plugins/sandbox` 和 `cmd/grasp` 的配置、装配及测试。
- Agent 从 `codex_login` 读取设备登录和续期设置，创建一个登录源。Sandbox 在构造登录中心时接收这个源。服务端装配到 `Agent.Connect` 时，登录中心通过 #1829 的 `LoginNotifier` 接口接收更新和撤销，凭据服务同时装入钩子。删除了 Agent Loop 的续期注册、配置输入和原模块，登录中心也不再替换登录源。
- 基础服务也用于空库初始化，此时无需启动轮询。项目核对已有沙箱和会话引用后才启动续期，避免在运行实例登记前发出通知。Agent 关闭时等候进行中的续期、保存和通知完成。
- 在仓库根目录运行 `go test ./cmd/grasp ./plugins/agent/codexlogin/... ./plugins/agent/credentials/... ./plugins/sandbox/runtime -run Codex -count=1`。完整产品测试用虚拟时钟、合成凭据和本地授权服务完成设备登录。核对沙箱时扫描次数为零，启动后扫描一次，重复启动并推进一分钟后总共扫描两次，刷新和实例写入各一次。关闭后推进五分钟，扫描和请求计数均未增加。
- 用 `go list -deps ./plugins/agent/...` 核对依赖，结果不含 Sandbox 或 Agent Loop。测试没有使用真实账号或外部授权服务。
