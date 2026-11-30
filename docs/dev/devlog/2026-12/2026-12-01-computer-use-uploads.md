# 2026-12-01（网页上传和云桌面工具）

- 日期：2026-12-01
- 范围：`sandbox-gateway/sandbox/`、`sandbox-gateway/scripts/`、`server/internal/{models,runtime,sandbox,services}/`、`CHANGELOG.md`
- 做了什么：配置 Chrome DevTools MCP 的 Solo 会话在首个普通回合收到上传指引。支持预览且配置该 MCP 的工作流从开场合约获得指引。直连预览由用户选文件。浏览器 MCP、系统选择器和 Playwright `setInputFiles` 都可配合页面断言验收。镜像固定 Chrome DevTools MCP 1.14.0。桌面 MCP 增加同步鼠标移动、可取消的等待和区域截图，并保护正在等待的请求免受重复 ID 干扰。
- 为什么：直接请求接口会跳过页面选文件、校验和反馈。CDP 连接还可能接受缺失路径，验收需要观察实际页面结果。把指引放在相关会话开场，可以避免每轮累积提示。
- 如何验证：本地 Chromium 和真实 Chrome DevTools MCP 通过普通文件输入框、按钮触发的选择器和缺失文件三项回归。运行时包构建成功，并验证了包内 desktop MCP 的工具清单和取消通知。Server 与沙箱全量 Go 测试、lint、vet、定向 race、根门禁、沙箱烟测和文档构建与审计均通过。Server 核心覆盖率 90.3%，沙箱核心覆盖率 97.1%。当前账号无权访问 Docker socket，容器镜像 E2E 和真实 Solo、测试 Agent 上传回合待在沙箱环境验证。
