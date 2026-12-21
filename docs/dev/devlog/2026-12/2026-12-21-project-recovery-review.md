# 2026-12-21 项目停机、会话重启和只读历史

- 日期 2026-12-21
- 范围 `server/cmd/server`、`server/internal/{projects,runtime,envauth,conversation,conversationops,handlers,gateway,sandboxops}`、`sandbox-gateway/{link,sandbox/internal}`、`web/src/components/conversation`、`docs/content`
- 停机前的 Git 差异采集可能写入新对象。先采集再记录工作区指纹，保留归档后和只读挂载后的复查。预检和恢复使用同一套仓库地址与凭据校验。即使备份后登记地址变化，原签出也能恢复，不采用新地址的凭据或提交身份。
- 关闭后重开会话会创建新的 CLI 目录。切换聊天标识时为有历史的当前上下文安排恢复，保留显式清空和压缩命令。删除工作区后，原会话仍可查看已归档的改动列表和文件差异，禁止刷新。
- Runtime 区分模型活动、后台任务和探测失败。原生快照可以保留后台任务，文件备份仍会阻止停机。无法判断活动时保留原实例，只有模型活动重置空闲计时。
- 验证时用真实 Git 复现未提交修改和改址后的冷恢复，用独立会话进程测试上下文接续和失败重试。用本地模拟模型运行 Codex 和 OpenCode，用模拟网关验证 E2B 快照和文件备份的不同处理。服务端全量测试、相关包竞态检查、Web 单测、项目与差异页面的 Playwright 用例及文档构建通过。
