# 2026-12-09 产物列表 OpenAPI 改为实际的筛选参数

- 日期：2026-12-09
- 范围：`server/openapi.yaml`、`web/src/lib/api/generated/openapi.d.ts`。
- 做了什么：`GET /api/artifacts` 的文档补上服务端实际读取的 `workflowId` 与 `session=1`，写明两者互斥时返回 `400 artifact_filter_conflict`，并补充该错误示例。原有的 `wf`（含 `__unnamed__`）保留为 `deprecated`，说明服务端不读取它，以免按文档生成的客户端出现破坏性变更。前端生成类型随之更新。
- 为什么：文档与服务端、Web 客户端不一致，按文档传 `wf` 会被忽略并返回全部产物。 [#1516](https://github.com/cocofhu/grasp/issues/1516)
- 如何验证：重新生成前端类型并通过 `check:openapi`，`vue-tsc`、路由守卫测试与 `oasdiff.sh`（无破坏性变更）通过。服务端行为与 HTTP 快照未变。
