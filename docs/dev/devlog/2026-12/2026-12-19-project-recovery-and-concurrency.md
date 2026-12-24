# 2026-12-19（工作树并发操作、交接恢复与首页重试）

- 2026-12-19，处理 [#1783 的工作树与交接审查](https://github.com/cocofhu/grasp/pull/1783#issuecomment-7863436347)。跨进程操作在检查和写入之间可能失效，重试时需要核对原操作的身份和结果。
- `server/internal/projects` 和 `server/internal/sandboxgw` 先移动工作树再逐仓复核，原路径被占用时保留暂存目录。签出回执保存起点，换起点前核对目录。合并按审查时的提交计算结果，在 Git 引用锁内复核两端，检查目标新增路径后再同步工作树并更新指定分支。
- `server/internal/chatsession`、`server/internal/soloflow` 和 `server/internal/solo/internal/store` 在派发检查点的同一把锁内保存准备中交接的停止状态。重连前取消仍可能执行的任务会返回恢复中。永久删除前等待执行器退出，写入消息的事务也核对会话。
- `server/internal/sandboxops` 在启动时接管已确认暂停的实例，保留恢复点。初始化期间用计数保护共享沙箱，只在确保环境就绪时持有恢复锁。
- `web/src/views/DashboardView.vue` 和 `web/src/lib/solo` 按项目与工作区保存发送快照，用版本号区分新草稿。显式创建成功后选择返回的项目。`web/src/components/solo/SoloLimitModal.vue` 按沙箱编号列出项目和会话，引导用户在沙箱管理页操作。
- 真实临时 Git 仓库覆盖并发写入忽略文件、切换到同一提交的另一分支、忽略文件同名冲突和丢失签出回执。SQLite、模拟网关和阻塞的执行器覆盖取消后立即重启、接管、回收与迟到写入。前端用 Vitest 覆盖首页重挂载、创建重试和共享配额，用 Playwright 在桌面 Chromium、手机 Chromium 与 WebKit 验证项目流程。
