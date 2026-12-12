# 2026-12-11 偶发测试的重跑统计

- **日期** 2026-12-11
- **范围** `.github/workflows/ci-flake-report.yml`、`.github/scripts/ci_flakes.py`、`AGENTS.md`、`web/e2e/{preview-artifact-modal,friendly-name}.spec.ts`。
- **做了什么** 在 PR 或 `main` 的 CI 重跑通过后检查先前尝试并记录疑似偶发。每周汇总 `main` 最近 14 天，以提交为统计单位。贡献说明记录两次重跑上限与登记所需证据。两组浏览器测试依赖 Playwright 的可重试断言，直接在状态就绪时截图。
- **为什么** 原有偶发问题已逐条复核。持续记录同一提交的失败与通过，可以比较治理前后的重跑成本。
- **如何验证** 离线用例覆盖失败后通过、取消、持续失败、旧门禁缺失和同提交去重。实际查询 GitHub Actions 的最近 14 天，70 个可统计的 main 提交中未出现失败后重跑通过的门禁。合入后的观测窗口由同一流程生成。测试机上两组 Playwright 测试各重复五次，共 25 个用例通过。
