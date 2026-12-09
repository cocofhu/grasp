# 2026-12-09 Solo 生命周期与执行快照测试等待沙箱绑定后再连接

- 日期：2026-12-09
- 范围：`server/internal/sandboxops/resident/sandbox_solo_lifecycle_integration_test.go`、`server/internal/soloflow/session/solo_execution_test.go`、`server/internal/soloflow/session/resident_fixture_test.go`。
- 做了什么：两个用例改用带连接闸门的假 ACP 服务，`solo.Create` 返回并保存沙箱 ID 后再放行 `connected`，与 #1561 对停止测试夹具的处理相同。用例主体、超时与断言不变。
- 为什么：假 ACP 过早回包时，就绪回调按尚未保存的 `sandbox_id` 找不到会话，用例偶发在 8 秒等待 running 或首条回复时超时。 [#1513](https://github.com/cocofhu/grasp/issues/1513) · [#1576](https://github.com/cocofhu/grasp/issues/1576)
- 如何验证：两个用例各定向运行 20 次、`-race` 各 3 次通过，两个包全量测试、`go vet` 与 `golangci-lint` 通过。只改测试代码。
