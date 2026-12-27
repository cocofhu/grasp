# 2026-12-27 为双副本演练分别配置 Runner 入口

- 日期为 2026-12-27。
- 范围包括 `scripts/backend_probe.py`、`scripts/check-postgres-ha.py` 和 `scripts/test-startup-probe.py`。
- 做了什么　同一主机上的两个 Server 共用一组端口分配记录。分配时排除本池 Gateway 和启动包读取端点已选的端口。每个副本用独立的 `127.0.0.1:端口` 监听 MCP，并通告对应的 HTTP 源地址。单实例 Docker 冒烟测试继续使用容器可达的默认入口。
- 为什么　[复审](https://github.com/cocofhu/grasp/pull/1951#issuecomment-8125133848) 指出的失败在本地复现。Gateway 就绪后，两个 Server 竞争默认的 `:8094`，其中一个因地址被占用退出。生产监听仍须在冲突时拒绝启动。
- 如何验证　运行 `python3 scripts/test-startup-probe.py`，以重复的候选端口检查两份配置。另在本地占用 `127.0.0.1:8094`，使用一次性 PostgreSQL 16、Redis 7 和 Moto 测试桶执行 `python3 scripts/check-postgres-ha.py`。两个副本的业务健康检查均返回 200，分别访问其通告地址时匿名 MCP 返回 401、业务健康路径返回 404。终止首副本后，另一副本保留登录态，重试仍只产生一个项目。同步备库提升和隔离恢复后均验证了回执、未读帧、附件、归档与旧写入方拒绝。
