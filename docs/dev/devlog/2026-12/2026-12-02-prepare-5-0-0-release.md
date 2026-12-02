# 2026-12-02（准备 5.0.0 破坏性主版本发布）

- 日期：2026-12-02
- 范围：`CHANGELOG.md`、`.env.example`、`compose.release.yaml`、`start.sh`、`CONTRIBUTING.md`、`.github/workflows/release-smoke.yml`、`sandbox-gateway/deploy/docker/README.md`、`sandbox-gateway/deploy/k8s/stack.example.yaml`、`sandbox-gateway/gateway/internal/config/config_load_test.go`、`docs/content/help/deploy-docker.md`、`docs/content/en/help/deploy-docker.md`
- 做了什么：将 `v4.0.4` 之后的全部 Unreleased 变更固化为 `5.0.0`（并在版本开头标注破坏性升级要求），把 Grasp、sandbox-gateway 与 universal-sandbox 的默认发布镜像标签、Docker/Kubernetes 部署示例、帮助文档、release-smoke 默认版本及 gateway 配置测试统一升至 `5.0.0`。
- 为什么：本版本将账号与会话迁入数据库、移除静态账号与旧迁移并要求 Grasp 与 Gateway 各自以空数据库和空数据卷全新安装（旧库启动即被拒绝），同时包含内置 SSH 网关、PostgreSQL 支持、腾讯云 AGS 适配器、子域名预览、工作区 diff 与快照、引用拖拽与云桌面剪贴板等多项主要能力，属于破坏性主版本升级。
- 如何验证：核对基线 `main` 全套 CI（`ci`、`ci-sandbox`、`ci-agent-e2e`、`e2e-restart`、`ci-docs`、`security`）通过；本地运行 `sandbox-gateway/gateway` 的 `go test ./internal/config/...`、`./.github/scripts/actionlint.sh`、`./.github/scripts/shellcheck-error.sh` 与 `docs` 构建校验，并确认相关部署配置无残留 `4.0.4` 标签。
