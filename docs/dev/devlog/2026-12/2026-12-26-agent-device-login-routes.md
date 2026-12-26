# 2026-12-26 由 Agent 直接装配 GitHub 和 Codex 设备登录路由

- 日期为 2026-12-26。
- 范围包括 `plugins/agent/routes`、`plugins/agent/credentials/httpapi`、`plugins/http` 和 `cmd/grasp`。
- 生成器将两个设备登录服务直接注入 Agent 的 `routes.Inputs`。Agent 在原有已登录分组挂载各自的状态、发起、轮询和取消端点。HTTP 删除了两项输入、处理器字段和取服务的回调，继续提供会话归属、审计和统一错误响应。
- 两个服务原本就由 Agent 创建，直接注入能让登录依赖与路由登记放在一起，避免 HTTP 宿主重复保存服务引用。
- 在仓库根目录运行 `go test ./plugins/http/handlers ./plugins/http/router ./cmd/grasp ./plugins/agent/credentials/internal/app -run 'Device|^TestM4CredentialOperationsHTTPContract$|^TestRoutesContract$|^TestCompiledRuntimeBindings$' -count=1`。两个本地模拟服务均通过发起、等待、成功、过期和拒绝测试。匿名发起返回 401，模拟服务未收到请求。八个端点在每个路由表中各登记一次，原有响应快照保持不变。未连接真实授权服务。
