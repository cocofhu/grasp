# 2026-12-31（夏令时回拨日的小时趋势不再重复累加）

- 日期：2026-12-31
- 范围：plugins/usage/api/stats
- 做了什么：补齐小时序列时按下一个本地整点或时区偏移切换点推进，窗口内每个本地小时只输出一次桶，结果按键排序。
- 为什么：回拨日的本地小时出现两次，桶键相同，趋势里两项都取到合并后的值，合计大于总量（#2079）。回拨两小时时重复的键并不相邻；调整 30 分钟时固定一小时的步长会漏掉当天的 23 点。
- 如何验证：`go test ./plugins/usage/api/stats/`，新增用例 `TestHourTrendFallBackCountsRepeatedHourOnce` 和 `TestGlobalTokenStatsHourTrendAcrossOffsetTransitions`。
