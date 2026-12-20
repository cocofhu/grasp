# 2026-12-20 统一项目沙箱的连接方式

- 日期　2026-12-20
- 范围　`server/internal/{gateway,config,handlers,mcp,preview,previewexpose,sandboxops}`、`sandbox-gateway/{gateway,sandbox,link,deploy,scripts}`、`web/src`、Compose、CI 和部署文档。
- 改动　Runner 和 Runtime 各自向 Server 建立认证连接。生命周期请求只交给所属资源池，项目服务通过绑定到当前实例的具名流传输。删除按连接选择传输方式、沙箱端口发布、反向 TCP 代理、沙箱内页面注入进程和对应持久化字段。预览脚本、会话票据与内容安全策略由 Server 处理。
- 原因　固定沙箱地址和发布端口会在重启与冷恢复后失效。新实例注册需要核对资源池和当前分配记录，连接中断后不自动重放写操作。Server 上的 HTTP、WebSocket 和 SSH 客户端通过进程所在主机的回环监听器接入。
- 部署　首次启动使用独立空库与存储。同一资源池使用稳定密钥，机器连接入口需在网页就绪前允许 WebSocket 升级。Kubernetes 示例用单独的 Service 处理两个注册路径。
- 验证　运行 Server、Runner、Runtime 和 link 的 Go 测试，验证旧配置拒绝、服务分发、多个资源池、断线和会话恢复。使用本地模型运行 Codex 与 OpenCode 的双会话测试。MiniInfra 上用 Docker 验证双仓和空项目的真实模型对话、桌面与手机浏览器、SSH、编辑器、文件上传及服务端重启。Kubernetes 与 E2B 通过驱动测试和模拟 API 验证，未在真实集群和云端执行。
- 补充验证　真实 IDE 打开后，编辑器辅助进程曾因继承项目工作目录而阻止空闲回收。编辑器现从独立运行目录启动，显式传入项目路径。新增回归用例核对这两个路径，保留原有的后台任务检测。预览脚本与图标测试只比较 Server 和 Web 实际发布的两份脚本。
- 控制台　从沙箱列表、详情、OpenAPI 和页面移除直连密码与服务端地址。会话与 IDE 复用控制台的链接生成方法，避免详情中路径颠倒。通过服务端响应快照和中英文浏览器用例检查。预览脚本和会话票据由独立函数处理，保留原有注册与上游校验顺序。
- 部署示例　更新首页、资源池登记、Docker、Kubernetes 与公有云接入说明。腾讯云 AGS 模板仅声明环境引导使用的 envd 端口，测试核对完整端口列表。
