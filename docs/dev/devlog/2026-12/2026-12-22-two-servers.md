# 2026-12-22（同一 Runner 连接双节点）

- `grasp init` 采用和正式服务相同的装配与释放顺序，离线初始化并输出安装 ID。`server.cluster` 拒绝 SQLite、缺少显式密钥或没有固定租户身份的运行节点。`deploy/single.yaml` 与 `deploy/cluster.yaml` 使用配置加载器测试。
- `scripts/check-postgres-ha.py` 在独立同步复制集上启动两个 Grasp 进程和一个真实 Runner。两个副本使用各自的工作目录和共同的持久卷，关闭 Redis。在一号节点登录、提交项目并强制结束该进程，二号节点沿用登录态、复用项目回执并核验路由。随后完成数据库提升及单独恢复。修正测试环境的凭据密钥生成格式，抽取共用 HTTP 探针。
- 本轮三种引擎全量 Go 测试共 125 个包通过，模块覆盖率全部达标。`go vet`、工作流、Shell、配置、架构、文档与枚举检查通过。
