# 2026-12-31（夏令时回拨日的小时趋势不再重复累加）

- 日期：2026-12-31
- 范围：plugins/usage/api/stats
- 做了什么：补齐小时序列时，同一个本地小时只输出一次桶。
- 为什么：回拨日的本地小时出现两次，桶键相同，趋势里两项都取到合并后的值，合计大于总量（#2079）。
- 如何验证：`go test ./plugins/usage/api/stats/`，新增用例 `TestHourTrendFallBackCountsRepeatedHourOnce`。
