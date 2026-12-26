# 2026-12-26 逐项验证选装插件和引用来源

- 日期　2026-12-26
- 范围　`cmd/gen-plugins/{combinations,product,web}_test.go`。
- 做了什么　复用 #1808 的临时目录和真实生成器，从 `full` 分别移除 Redis、Artifact、Reference、Workspace Changes、Page Harness 和 Web。移除 Artifact 时保留会话与 GitHub 引用，移除 Reference 时删除整项来源声明。另测保留全部插件但只启用 GitHub 引用，以及声明产物来源却缺少 `ReferenceAccess` 提供者。
- 为什么　#1809 需要同时核对选择清单与实际生成的入口。尤其是保留 Artifact 插件时，产物 API 可以继续使用，引用下载入口仍应随产物来源关闭。嵌入接口的裁剪留给 P4。
- 如何验证　在 Linux amd64 和 Go 1.26.12 下执行 `go test ./cmd/gen-plugins -run '^Test(CoreOnlyProduct|CorePluginsRequired|OptionalPluginCombinations)$' -count=1 -v`。11 组核心缺失、8 组选装与引用组合、核心基线及恢复生成均通过。另在临时构建目录用 `go list -deps ./cmd/grasp` 核对 7 个成功组合。切回核心选择后，产品清单、OpenAPI 和 5 份注册表与初始核心产物逐字节相同。
