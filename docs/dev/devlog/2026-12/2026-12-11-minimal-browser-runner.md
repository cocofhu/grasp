# 2026-12-11（固定最小插件版的 Chromium 验证环境）

- 日期：2026-12-11
- 范围：`.github/workflows/ci.yml` 的 `minimal-feature-build`。
- 做了什么：将该任务固定到 GitHub Actions 的 Ubuntu 24.04 运行环境。
- 为什么：`main` 的运行 48520240608 在 Ubuntu 26.04 上启动 Playwright 时，APT 无法取得 Chromium 依赖的字体包，阻止了最小插件版的浏览器验证和 `ci-required`。固定运行镜像保留原有 Playwright 安装和测试命令。
- 如何验证：运行 `.github/scripts/actionlint.sh` 与 `.github/scripts/shellcheck-error.sh`。PR CI 执行原有的最小构建和 Chromium 用例。
