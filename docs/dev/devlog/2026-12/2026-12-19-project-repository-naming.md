# 2026-12-19（统一项目与 Git 仓库的命名）

- **日期**　2026-12-19
- **范围**　`server/internal/projects/`、`server/internal/repositories/`、`server/internal/database/`、`server/internal/soloflow/`、`server/openapi/`、`sandbox-gateway/sandbox/`、`web/src/components/projects/`、`web/src/components/dashboard/`、`web/src/lib/api/`、`web/src/locales/`、`docs/dev/project-release.md`
- **改动**　共享同一沙箱的会话和工作区归属项目，使用 `Project` 和 `projectId`。登记的 Git 仓库使用 `Repository` 和 `repositoryId`。同步更新接口、工具参数、数据库、运行时、脚本及中英文文案。首页与侧栏共用项目图标，侧栏按工作区显示分支、会话状态、模型和最近活动时间。
- **原因**　原有仓库目录已经占用 `projects` 表名和接口路径。将项目与仓库分开命名，并用 `grasp_schema_v3` 区分新库，防止把旧仓库记录解释为项目。正式发布需使用独立新库。
- **验证**　运行服务端全量 Go 测试及项目、仓库、数据库、沙箱和会话的竞态检测。比对 SQLite、MySQL、PostgreSQL 三份新库快照，验证旧库被拒绝且原记录不变。运行前端构建、lint、单元测试、真实服务冒烟及桌面 Chromium、移动 Chromium 和移动 WebKit 的项目导航测试。
