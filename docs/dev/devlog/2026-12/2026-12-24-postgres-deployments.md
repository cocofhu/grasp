# 2026-12-24 用 PostgreSQL 启动 Server 和 Runner

- 日期为 2026-12-24。
- 范围包括 `start.sh`、`deploy/postgres`、发布和开发 Compose、E2B、`sandbox-gateway/deploy/k8s`、两端数据库配置、启动测试及中英文部署说明。
- Server 和 Runner 都定义了 `sandboxes` 表，列和索引不同。同一 PostgreSQL 16 实例为两个服务分别创建 `grasp` 和 `grasp_gateway` 库及同名账号。初始化时撤销公共连接权限。两个服务只读取各自的密码。
- Docker 默认只在回环地址发布数据库端口，数据和凭据分别持久化。Kubernetes 通过内部 Service 访问单副本 StatefulSet，初始化 SQL 来自 ConfigMap，密码来自 Secret。集群模式要求所有控制面节点明确配置数据库连接。
- 删除 SQLite 文件配置、自动备份和驱动回退。服务二进制不依赖 SQLite 驱动。单元测试通过显式注入的本地数据库运行。真实后端、重启和切换演练使用 PostgreSQL。
- 本地用源码构建的测试镜像执行首次安装和重启，核对管理员、表归属、密码保持和跨库拒绝。运行两个 Go 模块的测试、精简产品启动测试、PostgreSQL 主备切换及恢复演练、静态检查和文档构建。Kubernetes 清单经过严格类型解析，未部署到实际集群。
