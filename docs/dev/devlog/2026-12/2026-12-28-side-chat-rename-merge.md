# 2026-12-28 合并侧聊与任务重命名

- 范围为 `plugins/projects/web/components/projects/TaskRow.vue` 和 `cmd/grasp/serverschema/tables_gen.go`。
- 合入 #1976 的任务重命名入口和同名标题处理。左栏继续按主会话分组，保留会话删除入口。共享会话从右侧卡片打开。
- 重命名路由和侧聊 MCP 工具共同参与产品标识计算。用合并后的清单重新生成标识，保留主干对仅新增改名路由版本的 RC1 兼容范围。
- 验证了插件与工具生成结果、服务端安装与存储、改名和即时发送测试。项目及侧聊前端单测、类型检查、ESLint 和 Chromium 侧栏、侧聊与会话删除用例通过。
