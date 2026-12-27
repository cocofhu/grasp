# 2026-12-27 应用预览按登记和启动代次开流

- 日期：2026-12-27
- 范围：`plugins/preview`、`plugins/http/handlers`、`plugins/sandbox/gateway`、`plugins/page-harness`、`cmd/grasp` 及相关测试和文档。
- 做了什么：路径和独立域名共用应用传输。登记探测、健康复核、HTTP 及 WebSocket 分别开流。删除应用端口的本地监听和地址解析。保留唤醒、活动记录、首跳健康判定、请求头和响应隔离。路径页在不透明来源中使用本地取点。
- 为什么：另一个副本可以替换登记或重建沙箱。代理在开流前复核会话分配和登记行，把请求限制到当前资源池、实例、启动代次和端口。外部 URL 由浏览器访问。路径页无法使用独立域名的抽屉票据。
- 如何验证：`TestPreviewApplicationStreams` 检查路径、同名参数、中文回显和端点切换，`TestPreviewRechecksRegistrationAtDial` 检查同端口替换和实例变更。隔离 PostgreSQL、Redis 和两个 TLS Gateway 下，两台沙箱同时提供 5173，交换持有副本并核对断线回收。用有头 Chromium 检查资源、升级、反馈、新标签和取点，并用移除 Page Harness 的配置复核基础预览。
