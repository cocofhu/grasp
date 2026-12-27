# 2026-12-27 桌面重连后忽略旧查看请求和音频回包

- 日期为 2026-12-27。
- 涉及 `plugins/desktop-browser/{browser,routes,web,openapi}`、`cmd/grasp/desktop_test.go` 和生成的 Web 接口说明。
- WebSocket 升级后，就绪探测可能仍在进行。此时客户端断开，服务端尚未开始读输入，同一启动代次的旧请求可能晚于新窗口完成探测。现在 Server 在探测前记录请求顺序，在每个桌面上记录最近成功接入的顺序。旧请求在替换会话前退出。不同沙箱的探测仍可并行。
- 每个查看窗口都从 1 开始编号。声音开关的回包带回请求中的 `viewer` 和 `id`，拒绝旧请求时也保留原标识。浏览器只将两者都匹配的结果交给当前播放器。
- 用 `TestLateProbeCannotSupersedeNewViewer` 阻塞首次探测，确认新窗口接入后仍能收发画面、声音和键鼠事件，再验证正常接管和两条流释放。另测新窗口先关闭和其他沙箱先接入。用 `TestDesktopAudioRelay`、`TestDesktopAcrossServers` 和 `NovncPreviewPanel` 的同号回包测试核对旧拒绝不影响播放，当前请求失败仍提示重试。集成复验使用隔离 PostgreSQL、测试 S3、两个 Server 和本地 Chromium。
