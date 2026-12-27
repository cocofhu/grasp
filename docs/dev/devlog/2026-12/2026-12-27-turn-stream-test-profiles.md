# 2026-12-27 裁剪 Redis 插件后保留会话测试

- 日期为 2026-12-27。
- 范围包括 `cmd/gen-plugins`、`internal/{plugintest,databasetest}`、`plugins/{agent-loop/execution/session,redis}` 和 `sandbox-gateway/{gateway,sandbox}/internal/service`。
- 会话测试直接导入可选插件，导致物理移除 Redis 后整个测试包无法编译。现在由生成的测试装配按构建选择连接 Redis。未选择插件时，五个重试用例仍走原有的单进程路径。完整构建同时识别 Server 作业提供的 `TEST_REDIS_ADDR` 和 Gateway 作业提供的 `TEST_REDIS_URL`。显式 URL 优先。
- 双 Gateway 测试沿用传入的 Server 和 Runner 二进制。两者均未指定时，测试从同一份源码构建。Worker 复制原事件后追加轮内序号，实时传输和重放共享该结果。
- 验证时在私有副本中按 `scripts/build-profile.py` 生成并裁剪 `core-only` 和 `without-page-harness`，重新生成测试装配，核对 Session 测试依赖并编译。用专用 PostgreSQL 和 Redis 运行重试、乱序补缺、接管和双 Gateway 测试。原有会话测试里指定了其他数据库的夹具只在本地通过 Go overlay 适配 PostgreSQL。Worker 测试同时核对调用方的缓冲区、各操作的原序号、快照和后缀重放。
