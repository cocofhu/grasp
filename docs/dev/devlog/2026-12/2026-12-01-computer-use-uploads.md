# 2026-12-01（网页上传和云桌面工具）

- 日期：2026-12-01
- 范围：`sandbox-gateway/sandbox/`、`sandbox-gateway/scripts/`、`server/internal/models/prompts.go`、`CHANGELOG.md`
- 做了什么：Solo 和工作流共用网页上传规则。Agent 用沙箱里的 Chrome DevTools MCP 选择可读的文件，通过页面提交并确认回执。直连预览由用户选文件，Agent 再读取页面状态。测试 Agent 根据工具记录和页面反馈验收。镜像将 Chrome DevTools MCP 固定到 1.14.0。桌面 MCP 增加 `move` 和可取消的 `wait`，`screenshot` 支持指定区域。
- 为什么：直接请求接口会跳过页面选文件、校验和反馈。通过 CDP 连接的浏览器还可能接收指向缺失文件的路径，因此规则要求先检查文件可读性，再以页面结果判定上传。独立移动和局部截图可用于悬停和查看细节。
- 如何验证：本地 Chromium 和真实 Chrome DevTools MCP 通过普通文件输入框、按钮触发的选择器和缺失文件三项回归。运行时包构建成功，并验证了包内 desktop MCP 的工具清单和取消通知。Server 与沙箱全量 Go 测试、lint、vet、定向 race、根门禁、沙箱烟测和文档构建与审计均通过。Server 核心覆盖率 90.3%，沙箱核心覆盖率 97.1%。当前账号无权访问 Docker socket，容器镜像 E2E 和真实 Solo、测试 Agent 上传回合待在沙箱环境验证。
