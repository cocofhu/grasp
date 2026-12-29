# 2026-12-29 沙箱恢复、桌面预览和附件输入沿用当前业务入口

- 日期为 2026-12-29。
- 范围涉及 `plugins/sandbox/{manager,records,gateway/acp}`、`plugins/desktop-browser`、`plugins/http/handlers/internal/ports`、`plugins/agent-loop/execution/session` 和 `sandbox-gateway/sandbox`。
- 服务层先将附件写入沙箱。直接调用单次执行引擎时也会先写文件，每次重试都使用同一份带路径的文本。移除了旧的内嵌图片和 Cursor CLI 参数，保留 Claude Code 和 CodeBuddy 的 NDJSON 输入与回执、Gemini 的命令行输入和 DevEco 的工作目录参数。
- 容量预留测试在事务中检查持有者和预留状态。两个控制器交替接管时，旧任务迟到的回滚不能归还新任务的容量。公开的旧容量和按 ID 唤醒方法保留并标记弃用，当前控制器和预览端口只依赖实际使用的接口。
- 恢复测试通过 `ResumeTurn` 校验操作归属、提交位置、结束时间和用量。预览按名称唤醒并重新检查项目绑定。桌面测试从 `OpenInSandbox` 进入，删除了仅供测试调用的回放、VNC 启动和查看器视口转发，保留底层视口校准。
- 这些改动让测试在预留持有者、重连归属或附件路径出错时能发现回归。数据库、在线协议和历史记录保持不变。
- 验证覆盖内存与 SQLite 存储契约、PostgreSQL 并发容量、恢复和暂停会话回归、ACP 与桌面测试。沙箱模块的 provider、oneshot、streamjson、opencodejson、agents 和 service 测试使用本地命令替身核对真实参数、标准输入和文件可读性。模块 vet、lint 和核心覆盖率检查通过，核心覆盖率为 95.9%。
