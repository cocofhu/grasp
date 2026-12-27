# 2026-12-27 桌面画面与声音跟随同一次查看

- 日期：2026-12-27
- 范围：`plugins/desktop-browser/`、`plugins/sandbox/gateway/`、`plugins/http/mount/sandbox.go`、`cmd/grasp/desktop_test.go`、桌面预览帮助和 OpenAPI。
- 做了什么：删除桌面本地监听器。画面与可选声音分别打开 Gateway 的 Desktop 流，共用已授权的查看会话、资源池内的实例和启动代次。握手成功后才允许接入声音。关闭会话会中止进行中的握手并释放流，切换副本导致画面断开后由用户手动重连。
- 为什么：按名称重新查找声音可能把旧画面接到替换后的实例。旧查看者也不应通过重连启动已手动停止的沙箱。
- 如何验证：用 `TestDesktopMediaFollowsViewerAndLaunch` 在 CDP 地址不变时把 A 换为 B，检查旧声音请求被拒绝、重新进入后两路均来自 B。用 `TestViewerCancellationInterruptsAudioHandshake` 检查握手取消。用 `TestDesktopReconnectAfterManualStop` 检查停止记录保持不变且启动次数为零。浏览器复现时，先只看 A，再看带声的 B，晚开 A 的声音。切换 A 的 Gateway 后手动重进，停止 A 并重试旧请求，确认 B 持续播放，最后断开 B 并检查活跃流归零。
