# 2026-12-26（沙箱通过本池 Gateway 取得不可变启动包）

- 日期：2026-12-26
- 范围：`plugins/sandbox`、`plugins/http`、`sandbox-gateway`、部署配置和 API 生成物。
- 做了什么：移除 Server 公共下载路由。Server 随原有创建或启动请求发送整批引用，Gateway 通过独立只读入口取得指定包。授权绑定池、实例、分配身份、代次及清单。镜像先校验整批，再切换配置和运行版本。普通启动只补 Runtime，E2B 快照继续运行原进程。
- 为什么：沙箱引导只需访问本池 Gateway。发布进程退出、控制回包丢失或池内副本切换后，已受理的批次仍能在授权期内读取。第二包失败时不能留下混合配置或运行新程序。
- 如何验证：在隔离 PostgreSQL 测试库和回环网络运行 `sandbox-gateway/scripts/test-pool-bootstrap.sh`。发布两个版本并退出原进程，检查首次和冷恢复的目标地址与实际内容。运行 `test-inject.sh`、`test-runtime-bootstrap.sh` 和 Server、Gateway 定向 Go 测试，覆盖过期、错代、损坏、撤权及丢回包。
