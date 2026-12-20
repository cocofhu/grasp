# 2026-12-20（会话、工作区和项目沙箱的模块边界）

- 2026-12-20，调整 `server/internal/`、`server/modules/`、`server/openapi/`、`plugins/workspace-changes/`、Web 接口类型、模块指南和 CI 包路径。
- 会话服务负责创建和运行会话。模型选择、引用、工作区交接分别由 `conversationops/selection`、`references`、`handoff` 承担。`turnqueue` 管理排队、回执与重放。无效创建编号和请求内容冲突分别返回 400 和 409。
- `projects` 和 `changes` 通过不同的 Git 接口操作工作树，`gateway` 负责连接，`sandboxops/archive` 存取本地和 S3 归档。项目在启动探测期间可能换用新分配的沙箱，写回时会复核原分配与当前状态。
- 各模块声明自己的数据表，`serverschema` 汇总建表清单。架构检查加载 Go 导入图并核对表归属。路由检查按最长前缀核对每一条声明。删除三条没有对应操作的前缀。
- 验证覆盖了三种数据库的原始结构快照、重复交接与回滚、重启与迟到探测、路由与架构守卫、OpenAPI 类型生成及模块覆盖率。重复竞态检查改用当前的交接测试名，继续跑 20 轮。
