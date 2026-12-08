# Agentcatalog 模块

Agentcatalog 管理 Agent 定义、共享配置、角色模板、MCP 预设、ZIP 交换和工作区 Git 历史。

- `api` 定义 Agent 数据和配置、工作区、共享设置的接口。Studio HTTP 使用这三组接口。Engine、Workflow、Solo 和预览沿用同一 Agent 值，由调用方决定何时读取有效配置。
- `internal/app` 保存每个 Agent 的 `agent.json`、工作区目录和侧车 Git 仓库。单个 Agent 服务的锁串行保存、删除、改名、ZIP 操作、侧车写入及 Solo 初始化。共享配置有独立的目录和写锁。读取仍沿用原有时点。
- ZIP 按现有顺序校验、计划并写入。工作区批量导入在覆盖前创建备份，失败时恢复原目录。Studio 保存先校验，再建立侧车基线。恢复旧提交沿用原工作区和元数据边界。
- Onboarding 提供 Solo 的本地化内容和首次保存的配置。Agentcatalog 在原写锁内初始化或更新内置说明，保留已保存的自定义文件和旧配置字段。
- 组合根注入模型配置解析、绑定校验和产品能力校验。Backend 的默认目录和 Runtime 标签从同一编码工具清单生成。Agent 与运行图共享 `agentcapabilities` 中的能力类型。
- 改名仍由 HTTP 入口先更新 Agent 目录，再调用 Workflow 的原事务改写引用。该事务失败时入口沿用原反向改名流程。
