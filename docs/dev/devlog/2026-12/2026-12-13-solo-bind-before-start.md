# 2026-12-13 Solo 在启动沙箱前绑定会话

- 日期：2026-12-13
- 范围：`server/internal/soloflow`、`server/internal/soloflow/session`、`server/internal/solo/internal/store`、`server/internal/sandboxops/resident`。
- 做了什么：新建和重启 Solo 时，在预留沙箱名额后同步写入会话绑定和初始模型，再激活作用域并异步启动容器。绑定失败时释放尚未启动的占位。回调仍按会话 ID、沙箱 ID 和状态匹配。
- 为什么：网关很快返回时，成功或失败回调会在会话写入沙箱 ID 之前更新 0 行，随后会话一直处于 `starting`。把两次写入合为一条更新，启动后不再覆盖回调结果。
- 如何验证：新用例让真实启动回调完成后才允许打开方法返回。修改前成功和失败都卡在 `starting`，修改后验证首条回复、失败提示、重启后忽略旧回调，以及写入失败时释放名额。三个新用例与 `TestSoloPersistsProviderFailureFromACP` 均通过 `-race -count=20`。
