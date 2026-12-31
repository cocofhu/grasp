# 2026-12-31（项目永久删除的风险提示与只读 Git 预检）

- 日期：2026-12-31
- 范围：`plugins/projects/`、`plugins/sandbox/manager/resident/`、`plugins/sandbox/records/`、`web/src/lib/api/generated/openapi/`、`web/e2e/projects.spec.ts`、`docs/content/guide/workspaces.md`
- 做了什么：项目删除预检用 `git --no-optional-locks` 读取工作区。页面展示本地数据、活动任务、私人会话和未核实资源的风险。所有者输入完整项目名后，按项目锁内的最新范围关闭会话并直接清理沙箱。保留其他账号的私聊。实际清理失败时可以凭操作编号继续。归档、恢复和单独移除工作区沿用原检查。
- 为什么：#2110 中，Git 2.34.1 执行 `status` 时会改写关联工作树的索引，导致确认时工作区指纹变化。所有者确认永久删除的是整个项目，检查时的本地状态仅用于风险提示。
- 如何验证：用临时关联工作树运行 `TestProjectDeleteLinkedWorktree`，检查预检前后的索引和本地改动、未推送提交、活动进程的提示。测试跨节点确认、保存中等待、撤销工作区租约、私聊保留和失败续作。用 Playwright 验证桌面与移动端输入项目名即可提交，唤醒失败仍可删除。
