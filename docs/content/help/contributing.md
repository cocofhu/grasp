---
title: 贡献指南
navTitle: 贡献
description: 参与 Grasp 项目开发、本地构建文档站并运行对应模块检查。
section: support
order: 20
---

欢迎向 Grasp 贡献代码与文档。开始前请先阅读以下仓库说明：

- [CODE_OF_CONDUCT.md](https://github.com/cocofhu/grasp/blob/main/CODE_OF_CONDUCT.md)
- [SECURITY.md](https://github.com/cocofhu/grasp/blob/main/SECURITY.md)
- [CONTRIBUTING.md](https://github.com/cocofhu/grasp/blob/main/CONTRIBUTING.md)

面向贡献者与编码 Agent 的变更规则（含路径对应命令、质量门禁与变更边界）：

- [AGENTS.md](https://github.com/cocofhu/grasp/blob/main/AGENTS.md)

## 本地构建文档站（`docs/`） {#local-docs}

```bash
cd docs
npm ci --no-audit --no-fund
npm run build
```

本地预览：

```bash
BASE_PATH=/ npm run server
```

构建产物输出至 `docs/public/`。当涉及 `docs/**` 的提交合入 `main` 时，`ci-docs` 工作流会自动构建并发布至独立 Pages 仓库 `cocofhu/approving-pages`（需配置 Secret `PAGES_DEPLOY_KEY`）。

## 各模块验证门禁 {#module-gates}

改动 `plugins/`、`web/` 或 `sandbox-gateway/` 时，请按 `AGENTS.md` 中的路径映射在本地运行对应的测试、Lint 与覆盖率检查，不要仅依赖始终运行的 `ci` 基础门禁。
