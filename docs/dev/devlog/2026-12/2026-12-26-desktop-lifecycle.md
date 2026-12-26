# 2026-12-26 桌面与应用预览独立启停

- 日期 2026-12-26
- 范围包括 `cmd/grasp`、`plugins/agent-loop`、`plugins/mcp/host` 和 `plugins/http/handlers` 的测试替身。
- 应用预览独立绑定预览登记和沙箱操作。桌面负责空闲清理、查看会话和 `set_preview` 登记成功后的异步显示。桌面显示钩子绑定失败时，立即回收已经启动的清理任务。项目关闭时依次释放桌面和应用预览，保留数据库中的登记。
- 原来的异步显示任务可能在桌面关闭后重新连接，打开页面重试失败也会留下最后一次连接。现在停止桌面会取消并等待在途任务，再释放会话与连接。两次打开失败都在返回前断开连接。
- 在仓库根目录运行 `go test -race ./cmd/grasp ./plugins/agent-loop/browser -run 'Test(PreviewSurvivesDesktopStop|ProjectCloseReleasesDesktopAndPreview|StartStopIdempotent|StopDrainsDesktopWork|OpenInSandboxDialAndTabFailures|ShutdownDrainsPublishedNode)$' -count=1`。使用测试网关登记 3080 端口，桌面启动前、重复绑定失败后和连续停止两次后，同一代理地址均返回 HTTP 200，登记 ID 不变。并发关闭只断开每个引擎一次，服务退出后释放两项绑定。
- 运行 `PREVIEW_DESKTOP_LIVE=1 go test ./plugins/agent-loop/browser -run '^TestPlan_g2_liveContentCoversXvfb$' -count=1`，独立 Xvfb 上的有头 Chromium 通过窗口、全屏和取点检查。未覆盖真实远程沙箱中的端到端串流。
