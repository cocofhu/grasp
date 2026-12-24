# 2026-12-24 插件装配和跨节点恢复

- 涉及 `cmd/gen-plugins`、`internal/plugintest`、`plugins/agent-loop`、`plugins/conversation`、`plugins/mcp`、`plugins/reference`、`plugins/artifact`、`plugins/projects`、`plugins/sandbox`、`plugins/workspace-changes` 和 `web/src/plugins/api`。
- 持久队列在失去执行权后停止本地观察，保留新持有者的队首和等待项。临时写入失败仍允许当前任务继续。交付事务检查回复和帧的写入行数，避免回执存在但消息缺失。
- 网关迟到的分配结果按原始预留和实例 ID 登记，清理失败后继续占用容量并可重试。空闲扫描、活动登记和关闭常驻使用主库时间。工作区首次采集失败的成员保留不可用状态，稀疏工作树重新检查检出范围内的隐藏修改。
- Conversation 解析问答与表单，按问题和选项各自的范围预留 ID。引用插件负责启动时的仓库选择和固定摘要。项目扩展在测试中也会执行连接，分组输入按各阶段的最终依赖顺序排列。删除测试专用转发、旧编辑器开关和失效装配分支。
- 复制和撤回保留版本信息，超出合并限制时另存草稿。禁用 GitHub 后仍能按含井号的文件名搜索。产物读取分离会话归属和版本内容，预览保留名称空格，导出统一检查最终路径。
- `scripts/build-profile.py --verify` 在移除未选插件和引用来源后运行引用菜单、搜索、草稿及撤回用例。最小产品的二进制检查也覆盖原有的引用范围、会话摘要和交付回调。
- 验证覆盖真实 SQLite 换主与 WebSocket 取消、数据库故障注入、网关重试、真实 Git 工作树、生成器两种装配、产物版本和 ZIP 解包，以及 full 和 development 的编辑器交互。回归命令包括 `go test ./...`、`go run ./cmd/gen-plugins -check` 和在 `web` 下运行 `npm test`。
