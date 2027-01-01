# 2027-01-01 简化插件启动、运行配置和回合执行

- 变更涉及 `cmd/gen-plugins`、`cmd/grasp`、`plugins/storage`、`plugins/identity`、`plugins/conversation`、`plugins/sandbox`、`plugins/agent`、`plugins/redis` 和对应 Web 设置页。
- Server 启动时在数据库锁内对所选插件模型执行 `AutoMigrate` 和幂等初始化。路由和工具变动不再触发数据库版本检查。保留结构快照供测试使用。
- 每套部署使用独立的数据库、Redis 逻辑库和 S3 范围。删除安装记录和租户过滤，保留账户、会话和资源授权。使用 Redis 短期保管管理员设置码摘要，按账户记录判断是否已完成设置。
- 配置变更随发布生效。删除全局回合容量判断，保留会话内顺序和执行租约。系统资料归入业务设置，标题状态与消息发送者归入所属记录。
- 在 SQLite、MySQL 和 PostgreSQL 上验证表结构快照、并发启动、重复初始化和插件模型变化。验证多个副本争用首次管理员设置码以及不同会话并行执行。
