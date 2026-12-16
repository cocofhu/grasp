# 2026-12-14 工作流接管、取消清理和成功路径校验

- 日期为 2026-12-14。范围覆盖 `server/cmd/server`、`server/internal/{engine,run,chatsession,soloflow,workflowgraph,workflow,models,prompts,apperr}`、`web/src/{lib/workflow,components/canvas,locales,data}`。
- 引擎打开会话与回填运行的会话 ID 之间，Solo 已可能占用沙箱。取消一律保存清理意图，首次打开和关闭按运行串行并重新核对数据库。适配器按运行查找已有会话，不会在清理时分配新沙箱。启动时清理尚未回填 ID 的取消记录，完成清理后才允许手动重试。关闭失败时单独重试，不重复接管在线运行。
- 控制面只在调度前批量接管。数据库暂时拒绝重新排队时按退避间隔重试，关停可中断等待。开始调度后，退出的执行者只能把自己正在处理的运行放回队列。
- 草稿和启动校验从输入出发，沿两类边找出可达节点，再只对成功连线做拓扑排序。可达的成功环会阻止保存和执行，未连入流程的草稿仍可编辑。恢复先检查冻结图。连续成功路径最多通过节点数减一条边，计数保存在原有执行游标内，回退或显式重试时重置。
- 排队回合按运行和会话批量查询归属、状态与起始时间，只为当前要结算的终态加载详情。沿用数据库轮询，事件只供展示。16 条待处理消息轮询 8 轮，SQLite 回执查询从逐条读取所需的 128 次降至 8 次，不含运行、节点或会话读取。
- 定向验证包括 `TestSessionCancelBeforeBindingReleasesQuota`、`TestSessionCancellationDuringOpen`、`TestSessionTakeoverRetriesBeforeAdmission` 和 `TestSessionTakeoverBackoffStops`，使用单配额夹具、SQLite 写入拒绝和接管故障，在竞态检测下通过 8 轮。成功环、有效回退、启动、快照恢复和批量查询通过 3 轮。画布校验用例覆盖循环、可修复草稿和合法回退。
