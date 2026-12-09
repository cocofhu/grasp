# 2026-12-09（模块清单按模块拆分，不再提交汇总文件）

- 日期：2026-12-09
- 范围：`server/modules/`、`server/architecture.json`、`server/internal/buildmanifest/`、`server/internal/archguard/`、`server/internal/docguard/`、`server/internal/router/`、`server/Dockerfile`、`.github/`（`pr-policy.json`、`pr_policy.py`、`code_health.py` 及其测试、`CODEOWNERS`、PR 模板）、`AGENTS.md`、`CONTRIBUTING.md`、`docs/`、各 `MODULE.md`/`SEAM.md`
- 做了什么：
  - #1659。`server/modules.json` 拆成 `server/modules/<模块>.json`（42 个，每个只描述本模块）和 `server/architecture.json`（`layers`、`unitsOfWork`、`seams`）。按维护者决定，不再提交汇总文件。
  - 新增 `buildmanifest.ModulesJSON`：把拆分后的文件合成与原 `modules.json` 相同结构的 JSON，所有 Go 读取方（archguard、docguard、路由契约测试、`buildmanifest`/`gen-plugins`）改为通过它读取，解析逻辑不变。同时存在两种布局、`modules/` 下有非 `<名称>.json` 的文件、`architecture.json` 声明 `modules` 时报错；只有单文件时按旧布局读取，供历史版本和测试夹具使用。
  - `pr_policy.py` 在基线和候选版本上分别合成清单再比较，判断规则不变，提示中的路径为 `server/modules`；`code_health.py` 按两种布局读取当前与历史版本。`CODEOWNERS` 改为 `server/architecture.json` 与 `server/modules/`。
  - 文档中指向 `modules.json` 的说明按内容改为对应的模块文件或 `architecture.json`。
- 为什么：不同模块的改动落在不同文件，减少多人同时改清单时的冲突，并能按模块分配 CODEOWNERS。
- 如何验证：合成结果与拆分前的 `modules.json` 逐项相同（解析后比较）；archguard、docguard、路由契约测试、`buildmanifest`（新增拆分、旧布局、错误布局用例）、`gen-plugins -check` 通过；`test-pr-policy.py` 26 个用例通过（新增拆分布局两组）；`test-code-health.py` 新增的布局用例通过（另外两个用例需要 git 2.37，交给 CI）；golangci-lint 0 issues。
- 后续：archguard 的提示仍以 `modules.json` 指代合成后的清单，可另行改为具体文件。
