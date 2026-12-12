# 2026-12-12（OpenAPI CONNECT 操作可按 arch-exception 退役）

- 日期：2026-12-12
- 范围：`.github/scripts/oasdiff.sh`、`.github/scripts/oasdiff-connect.py`、`.github/scripts/test-oasdiff.py`。
- 做了什么：PR 带 `arch-exception` 时，`oasdiff.sh` 给 CONNECT 检查传入 `--allow-removal`，允许删除整个 CONNECT 操作，并在输出中逐条列出退役的路径。修改已有 CONNECT 契约（响应、继承的服务器、参数、安全设置及其引用）仍然失败，结构校验不变。
- 为什么：标准方法的破坏性变更在 `arch-exception` 下由 oasdiff 放行，CONNECT 检查却在任何情况下都拒绝删除，有意退役的接口无法通过。#1700 删除公开预览分享时，`CONNECT /public/approvals/preview-api/{ticket}/{path}` 因此被拦截。只放开整操作删除，静默修改契约仍被拦下。
- 如何验证：`python3 .github/scripts/test-oasdiff.py` 新增退役用例，覆盖无标签时拒绝、带标签时放行并输出路径；其余 12 个"带标签仍须失败"的用例保持不变。修改后连续运行 16 次均通过（首次运行出现过一次未复现的失败）。`shellcheck-error.sh` 与 `test-pr-policy.py` 通过。
