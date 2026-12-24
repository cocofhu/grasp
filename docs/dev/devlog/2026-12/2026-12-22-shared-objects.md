# 2026-12-22（统一对象存储）

- `plugins/storage/objectstore` 统一拥有本地和 S3 客户端。附件和沙箱备份共享一份配置，按租户和对象用途隔离键。附件在完整写入后提交元信息，读取时校验内容并支持媒体跳转。
- 同步 `internal/config`、配置文档与示例，删除未实现的 COS 入口和沙箱独享 S3 配置。
- `plugins/storage` 的本地跨节点和租户隔离测试、媒体范围请求、竞态检查及配置检查通过。`scripts/check-object-store.py` 用隔离的 Moto 服务验证 S3 分片上传、跨节点跳转、复位和删除，并接入 CI。
