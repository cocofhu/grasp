# 2026-12-09 E2B 就绪超时测试由测试控制截止时刻

- 日期：2026-12-09
- 范围：`sandbox-gateway/gateway/internal/driver/e2b/driver_test.go`。
- 做了什么：`bounded-deadline` 子测试不再依赖 40ms 的启动超时。测试给 `Create` 传入一个可手动过期的父上下文，等假 provider 收到第一次就绪请求后再让它报告 `context.DeadlineExceeded`，启动超时设为一分钟以免先于它触发。仍断言错误保留截止原因，并要求已创建的 guest 全部被删除。
- 为什么：`-race` 下 40ms 可能在私有 guest 状态初始化阶段就耗尽，返回不带截止原因的初始化错误，而不是用例要验证的就绪等待超时。 [#1634](https://github.com/cocofhu/grasp/issues/1634)
- 如何验证：该测试普通运行 50 次、`-race` 20 次通过，`e2b` 包 `-race` 全量、`go vet`、`golangci-lint` 通过。只改测试代码。
