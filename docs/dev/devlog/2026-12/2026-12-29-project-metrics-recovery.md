# 2026-12-29（隔离工作区磁盘统计，按交付回执验证项目冷恢复）

- 日期：2026-12-29
- 范围：`sandbox-gateway/sandbox/internal/{metrics,projectchat}/`、`plugins/sandbox/{gateway,manager/resident,locales}/`、`web/e2e/`、`web/vite.e2e.config.ts`、`docs/content/{,en/}help/`
- 做了什么：容器仅采集直接挂载到工作区且未发现其他挂载别名的完整 tmpfs，其他情况省略磁盘占用、容量和百分比。保留 E2B 客机统计。检查后台任务时识别容器 PID 1 接管的工作区进程。两条原生集成测试按完成事件位置确认交付，留一轮给重连后的控制端确认，并从源码挂载目录核对父仓库。浏览器测试等待实际请求、图片解码和侧栏收起，同帧测量缩进。补充旧备份恢复时隔离流量、核对对象清单和重放撤权与删除的步骤。
- 为什么：本地 PVC 和普通 emptyDir 的设备号可能不同于容器根目录，文件系统计数器仍然包含节点其他目录的写入。当运行时作为 PID 1 启动时，退出的 Shell 启动的后台任务会被它接管，原来的子进程过滤规则会漏掉这些任务。未确认的回复会阻止空闲回收，原用例遗漏回执导致冷恢复验证提前中断。
- 如何验证：运行 `go test ./internal/metrics ./internal/projectchat`，在 K3s 的 1 GiB 本地 PVC 外写入 512 MiB 并核对前后样本，对照磁盘与内存 emptyDir、Docker tmpfs 和 E2B 客机。用本地模型端点驱动真实 Codex 和 OpenCode，执行 `TestProjectChatNative` 和 `TestProjectIntegration`。用 Playwright 检查监控缺值、任务缩进、侧栏导航和历史图片懒加载。
