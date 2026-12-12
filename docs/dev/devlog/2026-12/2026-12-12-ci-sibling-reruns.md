# 2026-12-12 记录独立工作流中重跑通过的作业

- **日期** 2026-12-12
- **范围** `.github/workflows/ci-flake-report.yml`、`.github/scripts/ci_flakes.py`、`.github/scripts/test-ci-flakes.py`。
- **做了什么** 监听 ci 和 ci-required 等待的各个工作流。只在同一次运行内匹配同名作业的失败与后续成功，列出两次作业的链接。即时报告按提交、分支和事件查找关联运行。两周报表保留 ci-required 的重跑比例，另列任一受跟踪作业重跑通过的提交比例，两者均按有门禁结果的 main 提交去重。
- **为什么** #1712 原先只查 ci 的作业。如果 web-e2e 在 ci-required 首次结束前重跑成功，会漏掉这次恢复。两个工作流分别重跑时也看不到实际失败的前端作业。
- **如何验证** 11 项离线测试覆盖子工作流先恢复、两边分别重跑、只重跑失败作业、取消和跨提交隔离等情况。回放 #1709 两次运行的 GitHub API 数据，核对 minimal-feature-build 和 ci-required 的失败及成功链接。actionlint 通过。
