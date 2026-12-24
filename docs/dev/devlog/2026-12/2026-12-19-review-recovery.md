# 2026-12-19（处理 #1783 的恢复、工作树和重试审查）

## 会话执行与恢复

涉及 `server/internal/chatsession`、`server/internal/solo`、`server/internal/soloflow`、`server/internal/sandboxops/resident`、`server/internal/sandboxgw/acp` 和 `sandbox-gateway/sandbox/internal/service`。

- 恢复任务进入内存队列时，沙箱可能还没有确认操作。收到匹配的快照前，取消返回可重试的 503。接管后持久化取消意图，确认丢失时按原编号重连。通信失败保留队列并退避，观察者不会重发提示词。
- 队列写入在事务中比较上次读取的快照。恢复时生成新的执行标识，交接派发和结果写入校验归属。沙箱在同一聊天桥生命周期内对持久操作编号去重。
- 停止时传播清理错误，恢复会话前检查残留任务。用两个控制器交错接管、断线重连、真实 WebSocket 取消帧及数据库故障注入覆盖这些时序。

## 工作树、快照和历史

涉及 `server/internal/projects`、`server/internal/sandboxgw`、`server/internal/workspacechanges`、`server/cmd/server`、`web/src/locales` 和中英文工作区指南。

- 获取沙箱后按仓库锁定工作区并重新验证版本。单仓签出和进度写入期间持有行锁，SQLite 在此期间保留写锁。已有签出回执可供失败后重试。
- 将新增文件预先检出到私有目录，用独占硬链接发布。Git 继续负责已跟踪文件的更新和删除。工作树移除改为隔离保留，避免已打开目录中的写入被删除。隔离目录没有自动过期时间。真实 Git 用例覆盖并发写入、类型互换和过期签出。
- 从最新成员和签出时保存的起始提交补齐缺失基线。发布快照时重查成员，防止旧会话覆盖新结果。保留只读历史时维持最后活跃时间，活跃会话与最近 200 条历史分开取数。
- 无保留会话时，删除会话的事务同时回收快照、内容和基线，后台清理归档。测试覆盖可选仓重试、迟到的会话采集、回滚与提交、201 条归档历史。

## 首页和交接提醒

涉及 `web/src/views/DashboardView.vue`、`web/src/lib/solo` 和 `web/src/components/projects`。页面重建后从当前用户的内存草稿恢复原创建参数和请求编号，显式改选时重新创建。首次成功获取会话列表后才开始通知，按用户记录已见的交接会话。用 Vitest 验证断线重试和历史重新出现，用 Playwright 检查项目导航、交接与草稿。
