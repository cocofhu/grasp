# 2026-12-04 设置接口字段名与常规设置页对齐

- 日期：2026-12-04
- 范围：`server/internal/services/settings.go`、`server/internal/services/settings_test.go`、`CHANGELOG.md`。
- 做了什么：设置接口返回的字段名和校验报错改用常规设置页的新名称：E2B 空闲回收时间、沙箱数量上限、单个沙箱内存、Agent 无活动超时。内存低于 1024 MiB 时提示「单个沙箱内存必须为 0（使用默认值）或至少 1024 MiB」。
- 为什么：保存失败时报错会显示在页面底部，旧名称与旁边的字段标签对不上。
- 如何验证：`go test ./internal/services/ ./internal/handlers/`；单测断言数量上限与内存的报错文案。
