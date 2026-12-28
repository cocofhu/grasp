# 2026-12-26（启动授权写入确认与恢复响应丢失）

- 日期：2026-12-26
- 范围：`plugins/sandbox/gateway`、`plugins/sandbox/records/internal/store` 及相关测试和文档。
- 做了什么：普通和冷恢复发出启动请求后保留本次授权，发出前失去写入权仍撤销。发布授权时要求更新恰好一行，否则事务返回错误，调用方拿不到引用和令牌。
- 为什么：Gateway 可能在回包前已将启动交给后台。过早撤权会中断异步下载。数据库也可能无报错地跳过更新，导致其他副本无法读取已返回的引用。
- 如何验证：运行 `go test -race -count=1 ./plugins/sandbox/gateway ./plugins/sandbox/records/internal/store -run 'ResumeBundleHandoff|ResumeRechecksOwner|BundlePublishRequiresGrantUpdate'`。用本地 HTTP 替身接收一次启动请求后正常回包或断开连接，独立客户端均能下载原包。发送前失去写入权时没有发出启动请求，两条路径均已撤权。SQLite 和独立 PostgreSQL 测试库通过触发器跳过更新，发布失败，原两版仍可读。PostgreSQL 子用例需设置 `TEST_POSTGRES_DSN`。
