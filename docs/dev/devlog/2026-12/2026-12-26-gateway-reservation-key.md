# 2026-12-26 Gateway 按独立预留键查询（#1806）

- 日期为 2026-12-26。
- 范围包括 `sandbox-gateway/gateway/internal/{models,store,database/testdata/schema}` 和 `CHANGELOG.md`。
- 创建受管沙箱时，将安装 ID 和预留名生成的事务锁键写入 `sandboxes.reservation_key`。创建、查重和关闭共用此键，后续保存不改键。缺少任一身份字段时写入 `NULL`。全新 PostgreSQL 表和模式快照增加可空列及唯一索引。
- 旧查询会把其他沙箱的标签转换成 `jsonb`，一行无法转换的文本就能阻断其他安装的预留操作。按键查询保留了写入前的 NUL 校验、事务级咨询锁和读已提交隔离级别。
- 在本地隔离的 PostgreSQL 16 中，`TestReservationIgnoresUnrelatedLabels` 用合成标签复现了旧查询的 `22P05`。修复后，创建、查重、关闭和拒绝迟到请求均通过。另用直接插入验证唯一索引，回读确认无身份的记录都存为 `NULL`，并核对全新建表快照。配合本地 Redis 7 和模拟驱动，现有跨副本并发创建及创建与关闭竞争测试均通过。
