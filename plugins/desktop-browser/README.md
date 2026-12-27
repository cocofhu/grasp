# 沙箱桌面

[Desktop Browser](plugin.yaml) 为 full、development 和 headless 提供桌面连接。minimal 和[无桌面 Web 产品](../../cmd/gen-plugins/testdata/without-desktop-browser.yaml)保留聊天、IDE、终端和应用预览。

[Register](plugin.go) 从 `plugins.desktop-browser` 读取[查看上限和空闲时限](settings/settings.go)。项目对账后，启动钩子从 Sandbox 取得当前管理器，启动[浏览器服务](browser/MODULE.md)，通过 `preview.desktop` 向 [Preview](../preview/plugin.go) 绑定端口登记成功后的显示操作。绑定失败时回收清理任务。停止时先撤下查看入口并解除绑定，再取消显示任务、断开查看会话和 CDP 连接。应用进程和预览登记继续由原服务管理。

[路由](routes/routes.go) 使用 HTTP 的项目归属检查，VNC 和音频握手验证登录会话。音频不会唤醒已停止的沙箱。剪贴板每次读写都重新检查项目所有者。[Web 插件](web/plugin.ts) 提供桌面组件、镜像探测和连接地址。未选中时，注册端口使用现有应用代理，独立域名继续提供新窗口入口。

画面 WebSocket 连接成功后，`ready.viewer` 标识本次查看。声音使用 `/sandbox-audio/:sandboxId/ws?viewer=…`，在同一 Server 进程核对当前查看者、沙箱记录、实例和启动代次。多 Server 部署需将同一查看者的两个请求路由到同一进程。无法核对时拒绝声音，画面可单独使用。两路连接各自使用一条 Gateway Desktop 流，沿用沙箱内的 `/` 和 `/audio`。断开画面会同时关闭声音，停止沙箱后两路请求均不会唤醒它。

在仓库根目录运行以下检查。构建脚本只复制 Git 跟踪的文件，输出目录需为新目录。

```bash
go test ./plugins/desktop-browser/... ./plugins/http/handlers ./cmd/grasp
work="$(mktemp -d)"
python3 scripts/build-profile.py full --verify --output "$work/full"
python3 scripts/build-profile.py without-desktop-browser --verify --output "$work/chat"
```

要在无桌面产品中检查浏览器页面，可为上面的无桌面构建增加 `--smoke`。它需要 Docker、PostgreSQL 16 镜像、Moto Server 和 Playwright Chromium。浏览器用例在删去桌面插件的源码目录运行，使用会话和应用响应夹具。服务端的聊天分发和应用代理由 Go 测试独立检查。

在独立的空白 Chromium 实例上打开本机调试端口后，可在仓库根目录检查授权、真实 CDP 连接和停止。测试用本地 WebSocket 上游提供 RFB 标识和音频帧，使用独立测试数据库。

```bash
PREVIEW_DESKTOP_CDP=127.0.0.1:9222 go test ./cmd/grasp -count=1 -run '^TestDesktopConnectionAndStop$'
PREVIEW_DESKTOP_LIVE=1 go test ./plugins/desktop-browser/browser -count=1 -run '^TestPlan_g2_liveContentCoversXvfb$'
```
