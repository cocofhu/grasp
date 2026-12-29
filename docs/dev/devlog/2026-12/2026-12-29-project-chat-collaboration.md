# 2026-12-29（项目成员共用沙箱、会话与用量）

- 日期：2026-12-29
- 范围：plugins/{projects,agent-loop,conversation,artifact,preview,sandbox,usage,http,storage}、cmd/grasp/serverschema、web、sandbox-gateway/sandbox
- 做了什么：增加由所有者明确授予的执行权限。新共享会话沿用项目执行账号并记录真实发送人。重查连接和队列授权，限制历史、引用、附件和预览范围，展示项目共享用量。为中断的截图写入增加可恢复的记录。调整服务控制、终端、桌面输入仲裁和项目删除核对。修正模型用量重复上报。
- 为什么：同一项目的协作者需要接续任务并复用已有配置。升级要保留旧会话的隐私和原成员权限。节点切换、任务中止和重试不能使已撤回的授权继续生效或产生重复计量。
- 如何验证：运行会话服务的 TestProjectChat、项目成员和删除回归、共享预览 HTTP 测试、终端跨节点撤权测试、Runner 用量和桌面测试。通过 SQLite、PostgreSQL、MySQL 升级与结构快照检查新增表。监控可用 BenchmarkProjectMetricsBurst 分别模拟 100 和 1,000 个沙箱。真实部署的故障切换、恢复备份、手机键盘和混合负载需另行验证。
