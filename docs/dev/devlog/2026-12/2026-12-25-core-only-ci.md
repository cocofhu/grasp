# 2026-12-25 在 CI 中构建并启动只含 Core 的服务

- 日期　2026-12-25
- 范围　`.github/workflows/ci.yml`、`cmd/gen-plugins/testdata/core-only.yaml`、`cmd/gen-plugins/product_test.go`、`scripts/build-profile.py`、`scripts/backend_probe.py`、`docs/dev/feature-plugins.md`。
- 做了什么　为 `real-backend-e2e` 增加独立的 `core-only` 测试组合。生成器测试核对它等于 `minimal` 去掉 Page Harness 后的 11 个插件。构建在私有副本中删除未选源码，核对剩余目录与清单。冒烟测试只在该副本中给容器里的 PostgreSQL 用户提供初始化脚本的读取权限。HTTP 探针清除安装会话的 Cookie 后用新建账户登录，再从空项目列表开始验证重试。
- 为什么　四种标准产品都带 Page Harness，已有的无工具栏测试又保留 Web。#1804 需要持续验证两者同时缺席时的全新安装。开发指南改用仓库中的测试清单，复验无需手动修改 Git 索引，发布组合不变。
- 如何验证　在 Linux amd64 上按[开发指南](../../feature-plugins.md#选定产品)运行 `python3 scripts/build-profile.py core-only --output "$(mktemp -d)/product" --verify --smoke`。私有副本已删除 `artifact`、`page-harness`、`redis`、`reference`、`web` 和 `workspace-changes`，剩余目录、清单和 `go list -deps ./cmd/grasp` 中的插件集合一致。使用本地 Runner、PostgreSQL 16 空库和 Moto S3 完成安装与登录。同一 `requestId` 两次创建返回同一 ID，列表仅有该项目，`GET /preview-pick.js` 返回 404。
- 对照验证　`minimal` 的 `--verify --smoke` 通过，保留 12 个插件和取点脚本。两个产品只差一条 API 操作，6 个 MCP 工具一致。`go test ./...`、三种数据库的 `TestSchemaSnapshot`、`./scripts/cover-check-server.sh 90`（91.1%）通过。未在本地运行完整浏览器矩阵、跨平台构建、竞态检测或 Agent E2E。
