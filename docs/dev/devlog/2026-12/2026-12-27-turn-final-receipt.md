# 2026-12-27（原操作提交回答后确认交付）

- 日期　2026-12-27
- 范围　`plugins/agent-loop/execution`、`plugins/conversation/records`、`plugins/sandbox/{gateway,manager}`、`sandbox-gateway/{link,sandbox,gateway}`、`cmd/grasp` 及存储帮助。
- 做了什么　#1857 T4 以原轮次的终态助手行和归档中的 `prompt_done` 作为回执。助手消息、用量字段、终态和归档引用在同一事务写入。提交后按会话和轮次读回，发送前再次检查执行权。受管轮次由原 ACP 读取端发出带操作号和租约的取消，避免无归属的第二个取消打断回执。独立用量账本沿用原操作号去重。失联接管只核对原 Worker 的回执，跳过模型、工具和用量上报。队首仍按已有规则退出，外部操作待核对时仍冻结后续输入。
- 为什么　请求受理和输出游标都可能早于回答提交。即使浏览器全关，Worker 也要保留原帧并在连接上催确认。收到匹配的 ACK 后释放载荷，保留身份和完成位置，允许重查已释放的回执。断开流会停止催收，重连由现有队首按原操作发起。待确认期间原 Worker 避免空闲挂起。进程退出或代次变化会失去内存证据，保留待核对状态，交给 T8 存活核对。没有新增轮询全表、Redis 确认记录或重放路径。
- 如何验证　在独立 PostgreSQL、Redis 和本地测试 S3 上以 `-race` 跑 `TestFinalDeliveryPostgres` 与 `TestFinalReceiptKeepsReviewPostgres`。分别阻塞首次插入和提交前的写入，第二副本重发三次都得到原用户消息号，提交前无 ACK。丢弃首次 ACK 并重复催收三次，仍一问一答、两条归档事件和一笔 22 token 用量。待核对的两条输入保持原顺序。`TestTurnDeliveryHandoff` 使用两个本地 Gateway、真实 Runner 和合成 CLI、模型、独立追加工具，丢失两次 ACK 后切换 Server 和 Gateway，按原第 5 帧确认，三种进程各执行一次。Runner 单测检查错误身份、释放和释放后重查。未接入真实厂商或外部业务。
