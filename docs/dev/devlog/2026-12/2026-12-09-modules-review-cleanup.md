# 2026-12-09 #1637 评审收尾：收紧包行数上限、更新例外原因

- 日期：2026-12-09
- 范围：`server/internal/archguard/allowlist.json`、`server/cmd/server/main.go`、`server/internal/sandboxops/resident/{sandbox_launch_characterization_test.go,umask_*_test.go}`。
- 做了什么：
  - 四个超大包的行数上限降到实际行数：`engine` 13,801→13,795（含 #1474 第 7 项合入后的行数），`handlers` 14,576→14,558，`mcp` 7,028→6,245，`runtime` 9,619→9,380。
  - 白名单中指向已关闭 issue（#1469、#1471、#1472、#1473、#1491、#1496、#1653）的原因改为指向仍在跟踪的 #1649 对应小节和 #1627。键和条数不变。
  - `main.go` 退出前的注释写明后面的 `Stop` 调用只取消循环和定时器、不等待节点协程，与代码一致。
  - `TestSandboxLaunchPreparedSpec` 运行期间把 umask 固定为 022，快照记录的文件权限不再随开发机的 umask 变化。
- 为什么：archguard 只检查实际行数是否超过上限，行数下降后不会要求收紧，`mcp` 和 `runtime` 分别留有 783 行和 239 行的余量，新代码可以继续堆进超大包。原因里的 issue 已关闭，读者找不到后续跟踪的位置。umask 为 077 的环境里，该表征用例把 0644 记成 0600 而失败。
- 如何验证：archguard、docguard、i18nguard、`cmd/server` 测试通过；umask 077 下 `TestSandboxLaunchPreparedSpec` 通过，金标准文件不变；`go vet`、`golangci-lint` 通过。
