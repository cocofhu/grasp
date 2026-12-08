# 2026-12-08（Agent 目录和工作区历史归属）

- 日期为 2026-12-08。
- 范围涵盖 `server/internal/agentcatalog`、调用方、共享能力和模型环境、角色构建输入及既有 HTTP 契约。
- Agentcatalog 接管原 Agent 文件、共享配置、角色包、ZIP 和侧车 Git。组合根显式供应原有校验依赖。角色包源文件、工作区格式、锁范围、改名级联和回滚沿用原实现。
- #1472 用模块接口替代 `services` 内的跨层引用。#1473 登记 13 个已有路由，移除对应的 13 项例外。
- 用 49 项原 Gin 响应和已有 ZIP、侧车、双语角色包、级联回滚用例比对。复查原模式快照和注册顺序、生成文件、架构守卫及 OpenAPI 兼容性。[#1472](https://github.com/cocofhu/grasp/issues/1472#issuecomment-7508114588) · [#1473](https://github.com/cocofhu/grasp/issues/1473#issuecomment-7508114570)
