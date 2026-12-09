# 2026-12-09（archguard 新增四条边界检查）

- 日期：2026-12-09
- 范围：`server/internal/archguard`、`server/internal/archguard/allowlist.json`、`server/modules.json`、10 份 `MODULE.md`、`.github/scripts/code_health.py`、`docs/content/guide/modules.md`
- 做了什么：archguard 新增四条检查。一是组合根和测试支撑以外的模块，引用领域模块时只能使用对方的 `api` 包（同一 Go 包内的引用和扩展点提供者由原有规则处理，不重复报告）；二是登记的依赖必须在生产代码中实际使用；三是环检查从领域层扩展到编排层；四是 `internal/database` 以外不得新增 `database.Handle.Connection()` 调用。删除 `modules.json` 中 28 条未使用的依赖并刷新对应 `MODULE.md`，删除后编排层只剩 `soloflow`↔`sandboxops` 一个环。现有的 105 处实现包引用、18 个 `Connection()` 调用文件和这一个环登记进白名单，原因写明由 #1653 清理。新增 `testdata/boundaries` 夹具，每条规则都有正反两种用例。报告和代码健康度脚本增加 “api imports”“raw connections” 两类计数，`app cycle:` 计入环。
- 为什么：模块边界此前只执行了一半，旧问题没有被冻结，新代码可以继续绕过 `api`、新增未使用的依赖或绕过外层事务（#1653）。
- 如何验证：`go test ./internal/archguard ./internal/docguard ./internal/router ./cmd/gen-plugins ./internal/i18nguard`；`go run ./cmd/gen-plugins -check`；直接调用 `code_health.allowlist_counts` 和 `arch_metrics.archguard_counts` 核对新分类与报告解析。本机 git 2.34 不支持 `--since-as-filter`，`test-code-health.py` 与 `test-arch-metrics.py` 在基线上同样失败，交给 CI 运行。
