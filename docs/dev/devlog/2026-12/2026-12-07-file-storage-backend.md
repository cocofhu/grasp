# 2026-12-07 文件负载存储后端

- 日期：2026-12-07
- 范围：`server/internal/filestore`、`server/modules.json`、产物故障注入夹具、变异测试路径和模块文档
- 做了什么：按 #1491 第 1 步登记唯一的本地提供者，把磁盘读写和归档目录操作放到 `filestore/local`。原入口继续校验引用并装配 GORM serializer，读取返回可读、可 seek、可关闭的接口。
- 为什么：让调用方通过定义接入文件负载存储，同时保留原持久化、授权和 Range 行为。
- 如何验证：共享后端契约、原文件引用和关闭测试、产物 HTTP 金样与 ZIP、工作区归档、三库模式金样、全量 Go、覆盖率、archguard 及 Docs 和 CI 门禁。
