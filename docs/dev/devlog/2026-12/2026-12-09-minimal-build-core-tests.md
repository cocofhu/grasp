# 2026-12-09（最小构建运行全部服务端测试）

- 日期：2026-12-09
- 范围：`.github/workflows/ci.yml`、`server/internal/plugintest/references.go`、19 个依赖 `@ 引用` 插件的服务端测试、`docs/dev/feature-plugins.md`
- 做了什么：`minimal-feature-build` 作业的服务端部分由 7 个包和一条带 `-skip` 的数据库用例改为 `go test ./...`。新增 `plugintest.Requires(t, name)`，未选中该插件时跳过测试并写明原因。依赖 `@ 引用` 的 19 个测试（handlers 7 个、soloflow/session 11 个、database 中 `solo references` 子测试 1 个）在开头调用它；`TestM4SoloSubmitHTTPContract` 的快照包含一条引用请求，在最小构建中整体跳过。默认构建中这些测试照常运行。
- 为什么：原作业只覆盖少数包，不足以证明核心不依赖插件（#1658）。
- 如何验证：最小清单下 `go test ./...` 通过（`TestAdmissionConcurrentLimit` 在整套并发运行时出现一次时序超时，单独连跑 5 次通过，与插件无关）；默认清单下 `go test ./...` 通过；`actionlint` 通过。最小清单下前端完整单测有 29 个文件、210 个用例失败，记录在 #1658，本次不改前端。
