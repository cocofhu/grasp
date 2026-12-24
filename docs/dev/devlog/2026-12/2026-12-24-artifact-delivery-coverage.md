# 2026-12-24 文件交付事务测试

- 日期为 2026-12-24。
- 范围包括 `plugins/artifact/internal/delivery` 和 `internal/archguard/coverage-floors.json`。
- 文件交付从原模块分离后需要独立核对覆盖率。原先的间接测试没有覆盖回复上下文变化、当前执行权失效和队列载荷损坏的所有返回路径。
- 测试使用 SQLite、实际回执存储和消息写入器。分别在写回复和写事件时注入错误，检查回执、消息、事件与游标均回滚。恢复写入后重试两次，只有第一次会增加记录并推进游标。
- 运行 `go test -count=3 -coverprofile=delivery.out ./plugins/artifact/internal/delivery` 覆盖全部 19 条语句。按 `.github/scripts/module_coverage.py --update` 的计算结果为新模块登记 99% 的下限，其余模块的下限保持不变。
