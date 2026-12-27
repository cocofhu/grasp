# 2026-12-26 沙箱 Runner 只向所属资源池登记

- 日期为 2026-12-26，关联 #1849。
- 范围包括 `cmd/grasp`、`plugins/sandbox`、`sandbox-gateway/{gateway,link,sandbox}`、镜像构建、部署示例和配置文档。
- 每个沙箱只拨一个稳定的 Gateway WSS 地址。Gateway 校验池、实例、分配密钥和启动代次，按本机连接报告在线状态。Server 通过归属池的私有控制入口请求指定服务流，删除机器监听和沙箱内的 Server 地址列表。启动包短授权、平台工具授权和会话连接各自独立。
- 原来每增加一台 Server，沙箱都要多建一条连接。现在可独立扩容 Server。当前每个池的会话流量只使用一个 Gateway，尚未引入跨副本连接归属和转发。
- 用隔离 PostgreSQL、Redis、合成资源和 Linux 网络命名空间运行 `sandbox-gateway/scripts/test-runner-registration.sh`。分别创建 1、2、3 个 Server 客户端和 HTTP 监听，验证各自的 Session 回包和活动探测。断开后验证离线，再次登记后重复收发。两轮均只有一条 WSS，Server 收到零次登记，Runner 保留私有 Unix 套接字且无 TCP 监听。验证错池、未知实例、错误分配和过期代次被拒绝。
- 运行启动包隔离测试、三个覆盖率检查、四个 Go 模块的格式检查和配置、插件、编码工具生成检查。镜像等级升至 5，重复构建的本地运行包一致。未部署实际集群或运行全新安装验收。
- 同步中英文站点的配置表标题、变量说明和产品 smoke 使用的 Gateway 参数。文档轻量构建验证 836 页，检查两种语言的登记地址和代次字段。编码工具测试夹具的 21 个 Python 测试通过。
- 复审时在 `plugins/sandbox/gateway` 复现了旧 Get、暂停时的完整 List 和延后消费的快照关闭当前监听的问题。Server 按每个池内请求的发起顺序采纳观测，按实例核对当前 binding。延迟读与新观测冲突时只重读一次。使用真实 WSS、HTTP 升级和回显验证已建立的 SSH、重新拨号的 SSH 与应用流，覆盖同代恢复、换代与旧监听回收。
- Kubernetes 存量 Pod 在失去 Ready 时仍使用原有 EnvFrom。Gateway 等待其就绪，驱动确认停机后才更新 Secret。以 client-go fake、真实服务和 WSS 验证等待期间无写入、恢复后原身份可登记并收发。真实 Docker 隔离测试通过启动脚本记录两次代次，并核对容器、文件和权限。
- 按实际 Compose 和 K8s 清单修正中英文部署说明。只渲染 Docker、Kubernetes、E2B、AGS 和公有云五套双语演示，抽帧检查并核对十个发布页引用的 MP4、WebP 与渲染结果一致。
- 2026-12-27 复验发现，原有 Pod 等待 Ready 超过 `FinalizeTimeout` 后，Gateway 会把原实例记成启动失败。现将这次等待绑定到先前已运行的实例。超时结束本次等待，后续状态查询或启动核对可在生命周期锁内确认原实例恢复。用 150 毫秒超时复现并验证两条路径的 WSS 登记与 Session 回显，检查无重复启动、无凭据更新、同名资源重建和错误代次均不能沿用原连接。
