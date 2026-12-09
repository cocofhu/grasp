# 2026-12-09 沙箱镜像安装 npm 包时回退到官方源

- 日期：2026-12-09
- 范围：`sandbox-gateway/sandbox/scripts/install-agent.sh`。
- 做了什么：`npm_global` 先按镜像内配置的源重试三次，全部失败后改用 `registry.npmjs.org` 再装一次。镜像内默认的 npm 源不变。
- 为什么：Dockerfile 把 npm 源固定为 npmmirror。`@deepseek-ai/dsh` 依赖刚发布的 `@aws-sdk/core@^3.981.4` 时，镜像源尚未同步，三次重试都报 ETARGET，必需的 `deepseek_harness` 安装失败，构建沙箱镜像的 CI 作业随之失败。 [#1678](https://github.com/cocofhu/grasp/issues/1678)
- 如何验证：`bash -n` 与 error 级 shellcheck 通过；用假 `npm` 验证镜像源失败时第四次带官方源并成功返回，镜像源成功时只调用一次。镜像构建由本 PR 的 `sandbox-images`、`restart-reattach` 与 Agent E2E 作业验证。
