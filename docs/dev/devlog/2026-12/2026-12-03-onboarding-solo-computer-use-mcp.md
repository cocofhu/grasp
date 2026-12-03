# 2026-12-03（引导创建的 Solo 默认带 computer use MCP）

- 日期：2026-12-03
- 范围：`server/internal/services/onboarding.go`、`server/internal/services/onboarding_solo_test.go`、`CHANGELOG.md`。
- 做了什么：首次引导新建 Solo 时写入 `grasp-tool`、`chrome-devtools`、`desktop` 三个 MCP 预设，配置直接取自 MCP 页「快捷添加」的同一份预设。已存在的 Solo 保持不变。
- 为什么：此前引导创建的 Solo 没有任何 MCP，用户要在 Agent Studio 里逐个添加才能操作浏览器和桌面。`blender` 不在默认项中：`/usr/local/bin/blender-mcp` 只装在桌面镜像里，部分后端（如 DeepSeek）在 MCP 命令缺失时会拒绝启动会话。`grasp-desktop` 随运行时包进入所有镜像，没有桌面时返回提示，不影响会话。平台注入的 `grasp-tool` 会替换 Agent 中的同名条目，`chrome-devtools` 与共享 Agent 按名称合并，不会重复。
- 如何验证：`go vet ./...`、`golangci-lint run`、`go run ./cmd/gen-configdoc -check`、`go test ./...` 与 `./scripts/cover-check-server.sh 90` 通过；`TestOnboardingCreatesEmptySoloOutsideWorkflow` 在中英文下断言 Solo 正好带这三个预设且不含 `blender`，`TestOnboardingKeepsExistingSolo` 确认已有 Solo 不被改写。
