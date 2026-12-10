# 2026-12-09（pr-policy 按内容判断模块清单的改动）

- 日期：2026-12-09
- 范围：`.github/scripts/pr_policy.py`、`.github/scripts/test-pr-policy.py`、`.github/pr-policy.json`、`.github/CODEOWNERS`、`AGENTS.md`
- 做了什么：`server/modules.json` 移出 `protected_paths`，改由新增的 `manifest` 配置按内容判断：给已有模块新增 `paths`、`routes`、`tables` 条目不需要标签；改顶层的 `layers`、`unitsOfWork`、`seams`，新增或删除模块，改模块的其他字段，以及从模块中删除或移走已有条目，仍需要 `arch-exception`。报告中给出新增登记数和需要标签的改动数，清单不是合法 JSON 时即使有标签也失败。`CODEOWNERS` 扩展到全部受保护路径、白名单所在目录、三库模式快照和插件，并新增测试确保它与 `pr-policy.json` 保持一致。
- 为什么：外部贡献者没有加标签的权限，原规则让每个登记新代码的 PR 都要等维护者，标签加多了也会失去“例外”的意义（#1652）。
- 如何验证：`python3 .github/scripts/test-pr-policy.py`（24 项，新增 5 项）；临时删掉 `CODEOWNERS` 中的一行，一致性测试会报出缺失的路径。
