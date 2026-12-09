# 2026-12-09（oasdiff 支持按模块拆分的 OpenAPI 源文件）

- 日期：2026-12-09
- 范围：`.github/scripts/oasdiff.sh`、`.github/scripts/test-oasdiff.py`
- 做了什么：`oasdiff.sh` 先在基线和候选版本上合成 OpenAPI 文档再比较：有 `server/openapi.yaml` 时直接读取，否则按 `server/openapi/document.yaml`、`paths/<模块>.yaml`、`components.yaml` 拼接（与 #1660 的规则相同）。“未变化”的判断改为比较合成结果。
- 为什么：`pr-policy` 作业使用基线分支上的 `oasdiff.sh`。#1660 拆分 OpenAPI 前，基线上的脚本需要先能读取拆分后的布局，否则拆分 PR 无法检查。
- 如何验证：`test-oasdiff.py` 15 个用例通过（新增拆分布局的不变与变更两组）；shellcheck 通过；当前单文件布局下自比较报告未变化。
