# 2026-12-26（按资源池使用唯一的 HTTP 控制入口）

- 日期：2026-12-26
- 范围：`plugins/sandbox/gateway`、`sandbox-gateway/{gateway,link,deploy,scripts}`、Compose、配置参考与部署文档。
- 做了什么：Gateway 启动时要求 `SBGW_CONTROL_ADDR`，移除反向控制拨号、注册监听和专用探测套接字。Server 用已授权的创建池或保存的完整沙箱 ID 选择 HTTP(S) 客户端。只有带实例身份的 Runtime 才能向 Server 注册。保留 Runtime 回连地址、CA 和分配校验。
- 为什么：控制地址是池的访问入口。更换入口不应改变池或实例身份。一个池离线时，控制请求必须留在该池，已经连接的 Runtime 仍可传输项目数据。
- 如何验证：`go test -race -count=1 ./plugins/sandbox/gateway ./plugins/sandbox/manager/resident -run 'Test(PoolHTTPControlIsolation|PoolControlDeadline|RetiredRunnerPath|RuntimeDataIndependentOfControl|AuthorizedProjectPools|InterruptedCreateProbesOfflineRuntime)'` 通过。两个 HTTP 服务各收到一次创建、查询、状态、启动和删除。关闭 E2B 后五项均返回该池错误，未知池也未访问其他服务。项目级测试另用两个 TLS 服务核对创建、查询、恢复和默认池切换。临时 PostgreSQL 16 上的 `TestManagerLaunchContract` 三种时序均通过。未使用真实云资源或部署环境。
