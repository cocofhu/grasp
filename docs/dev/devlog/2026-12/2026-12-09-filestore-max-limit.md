# 2026-12-09 文件上限为 int64 最大值时保留内容

- 日期：2026-12-09
- 范围：`server/internal/filestore/local/store.go`、`server/internal/filestore/filestoretest/contract.go`、`server/internal/artifact/artifacttest/fake.go`。
- 做了什么：本地文件存储在上限为 `math.MaxInt64` 时不再构造 `limit + 1` 的 `LimitedReader`，整段读取并照常比较大小。Artifact 内存 fake 的同一写法一并修正，与真实实现一致。
- 为什么：`storage.max_file_bytes` 配为 `9223372036854775807` 时 `limit + 1` 溢出为负数，reader 立即返回 EOF，导入成功但保存为空文件。 [#1524](https://github.com/cocofhu/grasp/issues/1524)
- 如何验证：文件存储扩展点契约新增最大上限写入用例，修复前本地提供者得到空文件摘要与 0 字节，修复后通过。`filestore`、`artifact` 包测试、`go vet` 与 `golangci-lint` 通过。
