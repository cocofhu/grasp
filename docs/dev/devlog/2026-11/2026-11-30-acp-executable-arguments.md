# 2026-11-30（分离 ACP 启动程序与参数）

- **日期** 2026-11-30
- **范围** `sandbox-gateway/sandbox/internal/{acp,agents,provider,service}`。
- **做了什么** ACP 启动接口分别接收 provider 选定的程序名或路径和该进程的参数。Codex 从固定的 `codex` 名称查找程序路径，Trae 继续通过 `--model` 选择模型，Kimi 的启动测试直接校验实际参数。
- **为什么** `78ffa96d` 将 Codex app-server 接入共用的 `StartAgent`。CodeQL #42 把请求的 `reasoningEffort` 从 `-c` 参数经共享切片追踪到了 `argv[0]`，实际程序位置由 `exec.LookPath` 解析固定的 `codex` 名称得到。
- **如何验证** 用 CodeQL CLI 2.27.6 对 `cdda8f3d` 和改动后的沙箱模块分别运行 `go/command-injection`，告警从 1 条降为 0 条。沙箱 Go 测试、`go vet`、`golangci-lint`、脚本冒烟、运行时包构建、Agent 协议 fixture 和仓库门禁均通过，沙箱核心覆盖率为 97.8%。本机缺少 C 编译器及 Docker 套接字权限，竞态检测和完整 Agent E2E 由 CI 验证。
