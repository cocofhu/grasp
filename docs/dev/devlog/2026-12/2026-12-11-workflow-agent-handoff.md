# 2026-12-11（在同一沙箱切换工作流 Agent）

- 日期：2026-12-11
- 范围：`server/internal/soloflow`、`server/internal/sandboxops/resident`、`server/internal/sandbox`、`server/internal/solo`、`server/internal/prompts`
- 做了什么：同一 Agent 复用已有会话。切换 Agent 时，用 `Manager.Reprime` 更新原沙箱的配置和凭据，通过 `RouteHandoff` 重新连接。在一个数据库事务中更新沙箱与会话的 Agent。连接或保存失败时恢复原配置，后续可重试。
- 为什么：新对话可以让 Cursor 打开另一个 Agent 进程，但后端会把原有的环境变量交给该进程。换角色需要让规则、模型环境和凭据同时切换。
- 如何验证：在 Ubuntu 22.04 Docker 容器运行项目的 backend、`reprime.sh` 和 CI 的 Cursor SDK 替身。保留后端直接开新会话用时 32 毫秒，产生新的 Cursor bridge PID，读到更新后的配置文件，但继承原后端的环境变量。5 次重装配用时 1,134、1,140、1,135、1,138、1,137 毫秒。计入打开新会话后分别为 1,183、1,185、1,187、1,186、1,184 毫秒。每次均保留 Git 未提交改动。真实 Cursor SDK 的供应商推理与时延待有平台授权后验证。`TestUseSoloAgentRollsBackAndRetriesInSameResident` 和 `TestUseSoloAgentSaveFailureRestoresBothRecords` 验证连接失败、事务失败及重试。
