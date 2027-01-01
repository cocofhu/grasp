# 2027-01-01 Agent Studio 保存接口与前端检查

- 日期：2027-01-01
- 范围：`plugins/agent/catalog/api`、`plugins/http/handlers/testdata`、`plugins/agent/web/components/agent/AgentMcpPanel.vue`、`web/LIB_DOMAIN_MAP.json`
- 做了什么：将按内容版本保存的方法归入 Studio 使用的 Profiles 接口。为创建、读取、列表、重命名和还原响应补齐 revision 快照，登记保存模块，并恢复 MCP 帮助按钮的描边。
- 为什么：保存整个智能体定义属于配置操作。原来的工作区接口已包含八个方法。HTTP 快照还需要验证重命名和还原相同内容时版本保持一致。
- 如何验证：运行 Agent 目录测试、两个 M4 HTTP 契约测试和 enumguard。前端运行模块清单、帮助按钮、MCP 快速添加和 Studio 保存相关测试，五个文件共 101 项通过。
