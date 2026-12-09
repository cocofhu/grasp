# 2026-12-09 沙箱镜像浏览器层重试、GitHub 缓存导出失败不再判失败、Codex Fast 探针关闭插件同步

- 日期：2026-12-09
- 范围：`sandbox-gateway/sandbox/Dockerfile`、`.github/workflows/{ci.yml,ci-sandbox.yml,e2e-restart.yml}`、`sandbox-gateway/scripts/{codex-fast-mode-probe.mjs,test-agent-switching.py,test_agent_switching_test.py}`。
- 做了什么：
  - 沙箱镜像安装浏览器栈的一层改为与同文件其他 apt 层一致的五次重试，每次重新 `apt-get update`。`playwright install --with-deps` 也在这一层用 apt 安装 Chromium 依赖。安装的包和版本不变，不需要提高 `IMAGE_LEVEL`。
  - CI 工作流中五处 `cache-to: type=gha` 加 `ignore-error=true`。镜像已经构建并导入后，缓存上传失败只记日志，不再让作业失败。发布镜像的工作流不变。
  - Codex Fast 探针的 Codex 配置关闭 `plugins` 功能，不再在启动时从 GitHub 拉取官方插件清单。探针另外在每次停止运行时后记录仍存活的 Codex 相关进程，失败时另存模型夹具收到的请求记录，均放在已上传的 `codex-fast-mode/` 工件里，并加入运行器允许发布的文件清单。
- 为什么：
  - #1616：安全源用新版本替换旧包后，已下载的索引仍指向旧包，`libgstreamer`、`dbus`、`libcups2` 等返回 404。12 月 9 日 `release/modules` 的一次 Agent E2E 也因这一层失败。
  - #1620：`grasp-e2e` 缓存层上传返回 `not_found` 或 503 时，已构建好的镜像被判失败，真实重启用例没有运行。
  - #1591：`restored-fast` 回合失败时，运行时日志只显示请求已发给 Codex，之后 45 秒没有任何事件。本 PR 首轮运行新增的进程记录显示，停止运行时后仍有 Codex 启动的 `git fetch https://github.com/openai/plugins.git` 及持有 `shallow.lock` 的 `index-pack` 在 `codex-home/.tmp` 下运行。重启后的 Codex 与这些拉取共用同一目录，GitHub 慢时恢复后的首轮可能被拖住。探针只测 Fast 模式，本应只连本地模型夹具。
- 如何验证：actionlint 通过；`docker build --check` 无警告；探针 `node --check` 与 `test_agent_switching_test.py` 18 项通过。镜像层和缓存行为由本 PR 的 `sandbox-images`、`server-image`、`e2e-restart` 与 Agent E2E 作业验证。#1591 是否彻底消失需要观察后续运行；关闭插件后进程记录应不再出现这些 git 进程。
