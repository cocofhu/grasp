# 2026-12-29 按 PR 差异分配 CI 任务，减少空跑和重复构建

- **日期** 2026-12-29
- **范围** `.github/workflows/{ci,ci-agent-e2e,ci-sandbox,e2e-restart,security}.yml`、`.github/scripts/{ci_plan,test-ci-plan}.py`、`scripts/check.sh`。
- 做了什么
  - 参考 Orca 的 [PR 检查](https://github.com/stablyai/orca/blob/fd450c0c9107e5b8400520b271dc423907b82322/.github/workflows/pr.yml#L40-L76)，在 `changes` 中对比 PR 合并提交与第一父提交。改名保留新旧两个路径，空差异、缺少合并父提交、修改调度规则以及主工作流的 push 都跑全量。只创建实际需要的 Go 矩阵任务。`ci-required` 同时核对预期成功和预期跳过的任务，继续等待同一提交的其他工作流。
  - 把两种去掉 Artifact 的构建分别放到 `development` 和 `without-page-harness` 已准备好 Chromium、Go 和 S3 的任务里，继续执行 `--verify --smoke`。只改 Gateway 时仍验证原有六种组合。
  - 普通开发分支通过 PR 触发重启测试。保留 `main`、`release/**`、标签和手动触发。安全扫描仅取消同一 PR 被新提交替代的运行。
  - 参考 Orca 的[共享缓存策略](https://github.com/stablyai/orca/blob/fd450c0c9107e5b8400520b271dc423907b82322/.github/workflows/ci-cache-warmup.yml)，这五处 CI 镜像缓存只在推送到 `main` 时写入。沙箱与 CLI 工具、服务端与重启测试分别交叉读取可复用的构建层。镜像仍从当前检出构建，发布流程不变。
- 为什么
  - 12 月 29 日采样的 75 次 `e2e-restart` 运行中，29 个提交同时出现 push 和 PR，其中 16 对都成功。仅这 16 个分支 push 的作业就占用 24,844 秒。可对照同一提交的 [push](https://github.com/cocofhu/grasp/actions/runs/52475148513) 和 [PR](https://github.com/cocofhu/grasp/actions/runs/52475156863)。
  - 最近 10 次成功的 PR 主工作流中排除 1 次重跑，余下 9 次的 `minimal-feature-build` 执行时间中位数为 21 分 26 秒，其中两种去掉 Artifact 的构建步骤中位数为 9 分 32 秒。分摊到两个已有任务后无需再申请运行器。
- 如何验证
  - 用 `ce152a45a` 的原路径规则与新规则逐一对照 5,755 个跟踪文件，再把该版本起沿第一父链的 100 个合并差异作为 PR 输入回放。两套规则选中的检查一致，Go 矩阵从 480 个任务减至 226 个。回放只统计调度数量，端到端用时和缓存命中率需看后续 Actions 运行。
  - 用 Git 2.39.5 运行 `scripts/check.sh --base origin/main`，24 项通过。没有修改 Go 包，脚本跳过全量服务端单测。另用 GitHub Actions 表达式库验证 9 类变更和 5 个缓存写入条件，在只检出调度脚本的两层 Git 历史中核对仅改 Gateway 的结果。
  - 在隔离目录分别对 `web-without-artifact` 和 `web-without-artifact-with-reference` 执行 `--verify --smoke`。核对两份清单都移除了 Artifact，只有后者保留 Reference。两组 Chromium 回归、全新 PostgreSQL 和 S3 环境、网关启动、沙箱登录与桥接探测均通过。
