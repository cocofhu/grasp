# 2026-12-09（新增本地检查脚本 scripts/check.sh）

- 日期：2026-12-09
- 范围：`scripts/check.sh`、`CONTRIBUTING.md`、`AGENTS.md`
- 做了什么：新增 `scripts/check.sh`，按当前分支相对目标分支（默认 `origin/release/modules`，其次 `origin/main`）改动的目录，运行 `AGENTS.md` 中对应的本地命令：始终运行的 gate 检查；服务端的 gofmt、goimports、`go mod tidy -diff`、`go vet`、golangci-lint、只查改动代码的复杂度检查、三个生成器的 `-check`、架构守卫和改动包的测试；插件模块；前端的 `check:openapi`、lint、`vue-tsc` 和改动相关的单测；文档构建；网关和沙箱 Go 模块。缺少工具时记为 SKIP 并给出安装提示，任一检查失败以非零状态退出。`--all` 运行全部检查，`--full` 运行完整的测试套件。
- 为什么：外部贡献者此前要从 `AGENTS.md` 逐条复制命令，常常要等 CI 报错才发现问题（#1651）。
- 如何验证：`shellcheck` 无告警，`.github/scripts/shellcheck-error.sh` 通过；分别只改脚本、改服务端文件、改前端文件运行，选出的检查正确；故意制造的格式错误被 gofmt 和 goimports 拦下并以退出码 1 结束；前端未安装依赖时显示 SKIP。
