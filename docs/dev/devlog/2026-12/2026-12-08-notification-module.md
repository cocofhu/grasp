# 2026-12-08 通知领域与 HTTP 契约

- 日期为 2026-12-08。
- 范围包括 `server/internal/notification`、Run 的通知投影、通知 handler、模块与例外清单、`server/openapi.yaml` 和前端生成类型。
- 通知的已读标记、用户基线与分页放入独立领域。Run 继续使用原查询，通知通过只读投影组装列表。三条已有路由登记了响应、错误与请求结构。 [#1472](https://github.com/cocofhu/grasp/issues/1472) · [#1473](https://github.com/cocofhu/grasp/issues/1473)
- 去掉 Notification 对 Run 表类型的直接依赖，保留完成时间与 ID 排序、写入顺序和用户隔离。
- 用 20 份原 Gin 响应回放、重复写入与基线断言、路由和架构守卫、严格 OpenAPI 比对及三库模式快照验证。
