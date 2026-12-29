# 项目预览按会话和工作区展示，支持高清缩略图、刷新、清除和停用自动截图。

2026-12-28 · #2015

- Scope — plugins/preview, plugins/agent-loop, plugins/http, plugins/projects, sandbox-gateway/sandbox, scripts/build-sandbox-runtime.sh
- Change — 项目预览按会话和工作区展示，支持高清缩略图、刷新、清除和停用自动截图。
- Reason — Keep screenshots separate from the interactive desktop and private to each chat.
- Verification — Chromium rendered all three sizes, Go registration and access tests, schema upgrades, Web type checks.
- Review — Conversation 注入目录与回收查询，项目目录按会话归属分页，批量读取缩略图。会话删除提交后回收失效登记和文件，启动时重试未完成的清理。非法截图策略返回 HTTP 400。
- Review — 读取、刷新和清除缩略图都先验证登记号在当前平台无符号整数范围内。HTTP 回归测试确认非法值不会传给图片服务。
