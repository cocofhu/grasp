# 2026-12-09 澄清回复结束后保留进行中保存的下一轮模型选择

- 日期：2026-12-09
- 范围：`server/internal/run/visitselection/store.go`、`server/internal/engine/review_session.go`、`server/internal/engine/clarify_visit_choice_test.go`。
- 做了什么：澄清与评审回合在调用 provider 前记下 Visit 的下一轮模型字段。回复结算时由 `visitselection.Store.KeepNewer` 读取当前存储值，若与调用前不同，就把这六个字段（配置、模型、是否显式、推理强度、速度、提示码）写回内存中的会话行，再照常整行保存。字段读取、比较与回写放在拥有该表的 Run 模块。
- 为什么：回合在 provider 调用前读取整行 `ReactConversation`，结算时 `db.Save` 整行写回，把用户在回复进行中通过模型接口保存的选择恢复成旧值。 [#1555](https://github.com/cocofhu/grasp/issues/1555)
- 如何验证：新增两条 Engine 用例。回复被挂起时写入新选择，修复前释放后恢复为旧选择，修复后保留新选择；未改动时保持原选择。`engine`、`run`、`visitmodel`、`handlers`、`archguard` 测试，`go vet` 与 `golangci-lint` 通过。
