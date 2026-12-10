# 2026-12-09 Team 测试在结束时关闭共享内存库

- 日期：2026-12-09
- 范围：`server/internal/onboarding/internal/app/team_test.go`。
- 做了什么：`TestTeamBootstrap_CreatesRoster` 与 `TestCreateAgentFromTemplate_Conflict` 在测试结束时关闭各自的 `cache=shared` SQLite 内存库，原有数据库名、建表和断言不变。
- 为什么：连接未关闭时同名内存库在进程内保留，`go test -count=N` 的第二轮沿用旧数据，插入默认 Workspace 时报 `UNIQUE constraint failed: workspaces.id`。 [#1600](https://github.com/cocofhu/grasp/issues/1600)
- 如何验证：修复前 `-count=3` 两个用例均在第二轮失败，修复后 `-count=3` 与 `-race -count=3` 通过，`go vet` 与 `golangci-lint` 通过。只改测试代码。
