# 2026-12-24 本地对象存储启动与故障恢复

- 范围包括 `docker-compose.yml`、`compose.release.yaml`、Agent 目录和对话队列的对象存储测试。
- 原 MinIO 仓库已无法拉取，重启验收在启动控制器前就中止。两个 Compose 入口都改用 [IBM 的镜像副本](https://www.ibm.com/support/pages/minio-image-removal-quay-registry)，固定原版本的多架构摘要。存储服务和建桶工具共用同一镜像，外部 S3 的配置方式保持不变。
- 本地用临时目录分别运行两份 Compose 的 `local-s3` 服务，检查健康状态、重复建桶、写入、重启和读取。目录测试模拟上传成功后响应丢失与下载失败，核对旧检出和重试后的版本。队列测试注入归还预留失败，检查租约可见时文件仍可读，过期后其他节点可以回收。
