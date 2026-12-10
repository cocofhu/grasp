# 2026-12-10（准备 5.1.0 发布）

- 日期：2026-12-10
- 范围：`CHANGELOG.md`、`.env.example`、`compose.release.yaml`、`start.sh`、`CONTRIBUTING.md`、`.github/workflows/release-smoke.yml`、`sandbox-gateway/deploy/docker/README.md`、`sandbox-gateway/deploy/k8s/stack.example.yaml`、`sandbox-gateway/gateway/internal/config/config_load_test.go`、`docs/content/help/deploy-docker.md`、`docs/content/en/help/deploy-docker.md`
- 做了什么：将 `v5.0.0` 之后的全部 Unreleased 变更固化为 `5.1.0`，把 Grasp、sandbox-gateway 与 universal-sandbox 的默认发布镜像标签、Docker/Kubernetes 部署示例、帮助文档、release-smoke 默认版本及 gateway 配置测试统一升至 `5.1.0`。
- 为什么：本版本汇总服务端模块化分层与编译期功能插件（`#1637`）、全链路中英文双语 Agent/工作流与错误码支持、Solo 历史分页加载与长回合完整时间线保留、Codex 风格过程区与正文内嵌 `@` 引用标签、模型组站点化及多项沙箱运行时与界面稳定性修复；数据库结构与 `IMAGE_LEVEL`（3）均与 `5.0.0` 保持兼容，支持从 `5.0.0` 原地升级。
- 如何验证：运行 `sandbox-gateway/gateway` 的 `go test ./internal/config/...`、shellcheck / actionlint 与文档构建校验，确认全部部署示例与脚本无残留 `5.0.0` 默认镜像标签，并通过 PR 完整 CI 与 `pr-policy` 门禁。
