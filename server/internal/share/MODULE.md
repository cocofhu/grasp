# 分享

## 职责与调用方

本模块属于「产物、预览与工具」，管理人机门禁及评审的分享链接、应用预览分享、访客对话和嵌入式抽屉的票据与会话。

组合根通过 `share.New` 装配[链接](api/links.go)、[nonce 与预览票](api/tickets.go)和[嵌入会话](api/embed.go)契约。Engine 通过 `VisitorsFor` 绑定[访客对话](api/visitor.go)，在执行层继续处理回合、历史和连接。入口仍在原路由上执行会话鉴权、来源校验和限流，并用 [HTTP 适配](httpapi/)与[展示投影](presentation/)生成公开响应。链接令牌、票据和会话凭据各自沿用原发放入口及授权范围。

Run 模块提供绑定到原运行、门禁和评审迭代的读取，包括接管后的有效节点能力。审计通过注入的写入接口记录在原提交边界之后，记录失败沿用原处理规则。

## 表与事务

本模块拥有 `gate_share_links`、`gate_share_visitor_conversations`、`gate_share_nonces`、`gate_share_preview_tickets`、`embed_tickets` 和 `embed_sessions`。表定义位于 `internal/store`，由 [schema.Tables](schema/schema.go) 在组合根按原顺序注册。访客对话用原文件序列化方式保存消息，按链接和 lane 隔离。

创建和重发先读取绑定状态，再在 Share 自己的事务中撤销同实例的旧链接并插入新链接。审批和确认沿用各自的活动状态校验、nonce 消费、链接 CAS 和失败分支。撤销和消费保留原失效回调及连接关闭顺序。

预览票在有效期内支持重连，API 预览票续期仍绑定原分享。抽屉票据只能兑换一次。兑换标记与会话写入在同一事务中完成，写入失败时回滚兑换标记。失效通知按分享链接关闭相关预览连接并清理其派生凭据。

## 测试

在 `server/` 运行 `go test ./internal/share/...`。内存替身和真实 SQLite 共用嵌入会话契约，验证期限、声明作用域、一次性兑换和链接撤销隔离。Share 的 SQL 与权限用例在实现包，HTTP 金样在 `internal/handlers`。
