# 2026-12-26（沙箱启动包支持跨副本按摘要读取）

- 日期：2026-12-26
- 范围：`plugins/sandbox/{gateway,records,manager/resident}`、`plugins/storage`、`plugins/http`、`cmd/grasp` 和相关测试。
- 做了什么：复用安装级 S3 客户端，在 `bootstrap/` 下按清理窗口和 SHA-256 条件创建对象。整组回读校验完成后，锁定沙箱记录复核项目归属与分配凭据，在现有租约中一次提交摘要、长度、令牌校验值和期限。创建和恢复使用相同的发布流程。每次下载先查授权再校验指定版本。到期窗口内的对象由巡检清理。
- 为什么：原进程退出会丢失下载地址，复用读写缓冲区也会修改已发布内容。独立授权允许相同内容共用对象，按数据库时间分组回收可避免撤销、重试和延迟清理互相干扰。
- 如何验证：给 `TEST_POSTGRES_DSN` 指定临时 PostgreSQL，`GRASP_TEST_S3` 指向装有 `grasp-test` 桶的临时 Moto，运行 `go test -count=1 -v ./plugins/sandbox/records/internal/store`。子进程并发发布两个 4096 字节版本并退出，父进程重建客户端，分别逐字节读回。并发同内容、独立撤销、缺失、损坏、写入失败、归属变更和过期清理测试通过。另用 `go test ./plugins/sandbox/gateway -count=1 -run 'Bundle|Inject|Resume|Inputs|Create'` 验证创建与恢复。未连接真实资源池。
