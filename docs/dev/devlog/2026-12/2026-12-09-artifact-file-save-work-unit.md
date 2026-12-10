# 2026-12-09（Artifact 文件保存工作单元）

- 日期：2026-12-09
- 范围：`server/internal/{artifact,run,sandbox,sandboxops}`、文件导入接线及夹具、模块登记和事务例外名单
- 做了什么：Sandbox operations 在同一个事务内先通过 Run 所有者锁定文件命名空间。缺少 Run 行时由 Sandbox 锁定 ID 最大的回退记录，随后由 Artifact 锁定文件名并持久化版本。新文件沿用原 Run 工作流元数据读取时点。现有服务启动和停止仍依次使用原 Artifact 模块。
- 为什么：完成 #1474 第 8 项，让各模块访问各自的表，并保留命名空间、文件版本和事务行为。
- 如何验证：比对 SQLite、MySQL、PostgreSQL 的 81 条 SQL 和参数，检查回退、元数据错误、最后一次写入失败及已写入的文件负载。复验 MySQL 和 PostgreSQL 的实际锁等待、三库模式快照、表注册顺序及架构守卫。
