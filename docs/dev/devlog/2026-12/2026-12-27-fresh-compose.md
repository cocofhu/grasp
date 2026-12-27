# 2026-12-27 全新 Compose 安装与启动包回执

- 日期为 2026-12-27。涉及 `plugins/storage/objectstore`、`plugins/sandbox/records/internal/store`、`start.sh`、Compose 文件和沙箱 CLI 安装脚本。
- 条件 PUT 可能已经写入，客户端却没收到响应。仅在 SDK 给出传输错误、HTTP 状态为零且请求仍有效时，启动包发布者才按原键读回。校验仍使用待发布内容的长度与 SHA-256。所有包核验后，在原事务内检查归属和有效期，再一起提交授权。没有增加 PUT 或删除操作。
- 旧的默认镜像缺少当前资源池协议。全新安装改用 `compose.build.yaml` 构建同一份源码里的三张镜像。运行时由 Gateway 创建沙箱，Server 等待 Gateway 就绪。也可一起指定三张已构建的镜像。
- 安装函数在 Bash 条件中调用，不能依赖 errexit。Trae 安装程序遇到元数据下载故障时有限重试。下载、安装、版本和 ACP 自检逐步确认，最后才写标记。
- 验证用 `go test ./plugins/storage/objectstore ./plugins/sandbox/records/internal/store -run 'Test(Bundle|Conditional)' -count=1`、`bash sandbox-gateway/scripts/test-runtime-bootstrap.sh` 和 `python3 scripts/test-startup-probe.py`。断连代理保留实际 SDK 重试，回滚测试检查旧授权和对象内容。全新构建与本地模型验收结果记在 #1879 对应的 PR。
- 空闲 OpenCode 保持三个内置 MCP 连接时，工作区活动检查会看到它们继承的工作目录。运行包的 `scripts/grasp-runner` 先切到自身目录，`cmd/desktop` 的桌面服务和预置浏览器代理在根目录启动。保留原进程扫描与工作区保护。用 `go test ./internal/projectchat ./cmd/desktop` 检查工作区任务、同名进程、终端、分离服务和自定义浏览器命令。
