# 2027-01-01 服务端测试改用隔离的 PostgreSQL schema

- **日期** 2027-01-01
- **范围** `internal/databasetest`、`plugins/`、`cmd/gen-plugins/testdata`、`cmd/grasp/config`、`sandbox-gateway/`、`go.mod`、`go.sum`、`scripts/`、`.github/workflows/`、`.github/scripts/`
- **做了什么** 移除 SQLite 驱动的直接依赖、连接注入入口、专用锁和时钟及测试快照。每个测试使用独立的 PostgreSQL schema，重启和多控制器测试复用同一份连接配置，测试结束时删除 schema。故障注入改用 PostgreSQL 触发器。会话与嵌入票据使用数据库配置的时间精度。保留 MySQL 和 PostgreSQL 两套快照与契约测试。更正网关 PostgreSQL 测试中的旧注释和报错。
- **依赖版本** 主服务的 GORM 从 `v1.31.2` 调整到 `v1.30.5`，PostgreSQL 驱动从 `v1.6.3` 调整到 `v1.6.1`。原驱动要求 GORM `v1.31.2`，该版本的上游测试依赖 SQLite 驱动，每次执行 `go mod tidy` 都会补回删除的四行校验记录。网关的依赖版本不变。
- **为什么** 让测试覆盖部署时的行锁、事务和时间精度，避免为测试在业务代码中维护另一套数据库行为。配置和连接测试使用通用的文件驱动名，验证即使给出有效的 PostgreSQL 连接串也会拒绝不受支持的驱动。
- **如何验证** 用 PostgreSQL 16 和 MySQL 8.4 检查快照，在 PostgreSQL 上验证独立连接、隔离与清理。运行集群和对象存储检查、代码生成器检查、`go vet ./...`、`go mod tidy -diff` 和 `go list -deps -test ./...`。本地可用 `./scripts/with-test-postgres.sh go test ./...` 复用测试库或启动临时 PostgreSQL 容器。
- **CI 验证** 指南示例用同一脚本启动 PostgreSQL，确保 Go 测试生成 Web 用例要读取的搜索结果。本地缺少镜像时，通过仓库的网络重试脚本拉取 `postgres:16`。离线用例验证下载失败后可恢复、已有镜像会被复用、测试失败时只执行一次且返回原退出码。
