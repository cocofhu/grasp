# 2026-12-24 修复 PostgreSQL 切换后的 Gateway 和 Agent 检查

- 日期为 2026-12-24。
- 范围包括 `.github/workflows/ci-gateway.yml`、`sandbox-gateway/gateway/internal/{dbtest,service}` 和 `sandbox-gateway/scripts/test_agent_switching_test.py`。
- Gateway 检查启动 PostgreSQL 16 服务，为覆盖率测试传入动态端口。此前没有配置测试数据库，持久化、启动锁和结构快照用例被跳过。新增测试验证不同 Runner 的数据库连接相互隔离，测试退出后清理临时 schema 并恢复环境变量。
- 补测沙箱文件归档后释放工作负载的流程。过期、重复或重启前签发的确认票据都不能释放工作负载。
- Agent 初始化单测此前用同一个模拟结果代替安装码和 Docker 端口查询。现在单独模拟数据库创建，核对连续两次启动时 Server 和 Runner 使用各自配套的数据库，并继续核对管理员密码每次更新。
- 本地运行 Gateway 覆盖率检查，接入 PostgreSQL 时为 90.9%，未配置测试数据库时为 90.1%。保留原有 90% 门槛和统计范围。Agent 的 21 项 Python 测试、52 项 Node 测试及仓库静态检查均通过。
