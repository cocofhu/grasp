# 2026-12-26 用量统计、事件查询与模型计价迁入 Usage

- 日期：2026-12-26
- 范围：`plugins/usage/`、`plugins/conversation/`、Identity 的安装设置、Agent Loop 会话用量、HTTP 装配、产品清单和 OpenAPI 类型。
- 做了什么：Usage 挂载 `GET /api/stats/token`、`GET /api/stats/token/events` 和 `/api/stats/token/pricing` 的 GET、PUT 操作。统计和明细在每次查询中各用一个账本快照逐页取数，共用筛选、模型归属及价格计算。会话任务在校验归属后按同一价格表计费。Identity 读写安装设置，Conversation 保留独立的平台状态查询。删除原报表服务和 HTTP 转发，按现有产品重新生成清单。
- 为什么：账本事件已按模型拆分。直接对每条事件计价可以去掉先还原模型映射再拆分、重复分摊费用的处理，也能让改价后的汇总、明细和会话费用保持一致。
- 如何验证：在仓库根目录运行 `go test ./plugins/http/handlers -run 'TestUsageStats|TestReporting(Read|Pricing)HTTPContract|TestPlatformStatusIndependentOfReporting' -count=1`。上海时间午夜前后两种模型的三条记录合计 2,375,000 Token、10.5 元，次日 875,000 Token、6 元。按模型筛选后第二页费用为 4.5 元。替换价格后次日费用为 2 美元，未定价 750,000 Token。匿名读取、成员改价、越权读取会话分别返回 401、403、404。统计依赖缺失或读取失败时，平台状态仍返回 200。原有 HTTP 响应快照保持不变。
