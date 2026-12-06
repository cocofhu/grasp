# 2026-12-05（引擎写入的节点与运行文字按语言生成）

- 日期为 2026-12-05。
- 范围涵盖 `engine` 的节点执行、结果判定、接管、复审恢复、访客通道、交接与标注，`services/run_failure.go`、`sandbox_run.go`，`runtime` 的日志归档接口，`models.Graph`，新增 `prompts/locales/<lang>/node.json`、`run.json`、`run_failure.json`，并扩充 `engine.json`、`handoff.json`。
- 节点写入的结果、失败原因和对话占位按节点语言生成；运行级文字（`failRun`、运行失败汇总、批量收尾的节点错误）按运行的统一语言生成：`models.Graph.AgreedLanguage` 在所有 Agent 节点语言一致时返回该语言，否则返回默认语言。`Graph.NodeLanguage` 取代了引擎和服务层各自的节点语言查找。
- `failRun(runID, key, args)` 只接受目录键；`missingOutcomeErr` 返回目录键，是否可重试按键判断而不是比较文字。
- `ArchiveRunSandboxLogs` 返回日志缺失原因的目录键，`AggregateRunFailure(runID, degradeNote)` 按运行语言渲染；`DisplayReason` 用同一语言拼接节点与日志说明。执行后端未接沙箱服务的三种情形合并为同一条说明。
- 发给 Agent 的文字也按节点语言生成：访客对话说明、页面操作 session 前缀、标注包的范围说明、平台代写的交接说明（与 Agent 自己写的交接说明一样使用上游节点的语言）。
- 旧对话里没有 `FailureKind` 的 `(已中断)` 仍按文字识别，新消息的占位文字按语言生成。
- 验证：Go vet、golangci-lint、全量 Go 测试；新增英文节点用例；`i18nguard` 基线 `engine` 180→115。
