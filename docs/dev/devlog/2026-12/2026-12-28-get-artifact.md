# 2026-12-28 按版本授权并复用 Runner 本地副本

- 日期：2026-12-28
- 范围：`plugins/artifact`、`plugins/mcp`、`plugins/reference`、`plugins/agent`、`plugins/conversation`、`cmd/doctor`、`sandbox-gateway/sandbox/internal/projectchat`、Web 工具清单和中英文帮助。
- 做了什么：`get_artifact` 按 ID 和版本或已附加的引用取文件。平台按轮次核对权限，查询目标版本的元数据。Runner 合并同版本下载，校验完整性后发布本地副本，每个请求返回前复核权限和可见路径。
- 为什么：同一项目的多个聊天会复用同一沙箱。缓存不能充当授权，源文件更新也不能改变已附加的版本。撤权后允许已复制的文件留在本地。
- 如何验证：在仓库根目录运行 `go test ./plugins/artifact/... ./plugins/mcp/... ./plugins/reference/... ./cmd/doctor`。在 `sandbox-gateway/sandbox` 执行 `go test -race ./internal/projectchat -run GetArtifact -count=20`，覆盖并发取用、撤权、跨轮、路径替换和中断重取。在独立 PostgreSQL 和网络命名空间中，用打包的 Runner 运行 `TestIsolatedRunnerGetArtifact` 和 `TestRunnerPinnedReference`。B 命中缓存后撤回 v2 分享，在途及后续按 ID 的请求都被拒绝。独立附加的引用仍可取回原版本。
