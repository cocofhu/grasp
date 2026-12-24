# 2026-12-21（收拢项目会话入口和跨实例队列操作）

- 日期为 2026-12-21。
- 范围涵盖 `server/internal/{gateway,sandbox,sandboxops,conversationops,turnqueue,handlers}`、`server/openapi`、`web/src`、`sandbox-gateway`、根目录 Compose 和中英文部署文档。
- 移除沙箱级 Agent 字段和无会话绑定的聊天入口。独立模式保留自身页面。项目桌面剪贴板与 VNC 共用 Runtime 客户端。撤回、调序和立即执行按当前任务的执行权转交，原队列确认写入后才返回成功。
- Runner 按资源池对账，保留未确认的创建记录。状态查询不再分配服务端口。只有完整清单能用于回收本池已断开且确认失效的监听。把项目启动参数与短期文件的发布从连接管理中分离。
- 一个项目允许多个会话共用沙箱。沙箱级聊天页无法确定会话。跨实例操作需要校验实际执行者，资源池短时离线也不能当成删除证明。
- 验证包括三种数据库的结构快照和队列测试、Go 竞态检查、真实 Codex 与 OpenCode CLI 连接本地模拟模型、Chromium 项目与剪贴板测试，以及 Runner 部署配置检查。
