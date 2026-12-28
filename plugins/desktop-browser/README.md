# 沙箱桌面

[Desktop Browser](plugin.yaml) 为 full、development 和 headless 提供桌面连接。minimal 和[无桌面 Web 产品](../../cmd/gen-plugins/testdata/without-desktop-browser.yaml)保留聊天、IDE、终端和应用预览。

[Register](plugin.go) 从 `plugins.desktop-browser` 读取[查看上限和空闲时限](settings/settings.go)。项目对账后，启动钩子从 Sandbox 取得当前管理器，启动[浏览器服务](browser/MODULE.md)，通过 `preview.desktop` 向 [Preview](../preview/plugin.go) 绑定端口登记成功后的显示操作。绑定失败时回收清理任务。停止时先撤下查看入口并解除绑定，再取消显示任务、断开查看会话和 CDP 连接。应用进程和预览登记继续由原服务管理。

[路由](routes/routes.go) 使用 HTTP 的项目归属检查，查看连接验证登录会话。开声时再次检查归属和运行状态。剪贴板每次读写都重新检查项目所有者。[Web 插件](web/plugin.ts) 提供桌面组件、镜像探测和连接地址。未选中时，注册端口使用现有应用代理，独立域名继续提供新窗口入口。

浏览器只打开 `/sandbox-vnc/:sandboxId/ws`。握手成功后，`ready.viewer` 标识本次查看。浏览器在这条连接上发出 `{"type":"audio","viewer":"…","id":1,"on":true}`，用相同的 `id` 和 `on:false` 关声。每次再开声递增 `id`。服务端用 `type:audio` 和 `on` 确认状态，即使拒绝请求也原样返回请求的 `viewer` 和 `id`。浏览器只处理这两项都匹配当前请求的回包。服务端二进制消息的首字节为 `1`（RFB）或 `2`（48 kHz 双声道 s16le PCM），客户端二进制输入仍为原始 RFB。删除独立音频路由会改变生成的 `ProductID`。按本阶段的全新安装约定使用同一版本的 Web 和 Server。重新进入可由任何 Server 副本处理，无需会话亲和。

Server 按同一沙箱、实例和启动代次分别打开两条 Gateway Desktop 流，对接沙箱内的 `/` 和 `/audio`。画面按顺序转发，浏览器写入繁忙时跳过过期声音。关声或音频握手失败不影响画面。断开画面会取消声音握手并关闭两条流。客户端停止键鼠续期，只归还本次接管的控制。重连不会唤醒已停止的沙箱。

CDP 控制跟随同一个查看会话。Server 用登录用户和沙箱记录核对归属，按记录中的资源池、实例和当前启动分别打开 Browser 流。就绪探针和 Rod 各自通过 `/json/version` 发现浏览器，升级只使用返回的 `/devtools/browser/<id>` 路径。沙箱内由 Runner 连接回环 CDP，Server 只为 Session 保留本地监听。取点和导航会重新检查归属、运行状态及启动绑定。切换 Gateway 后重新进入桌面，仍按原规则选用第一个普通页面。关闭查看窗口不会关闭 Chromium。

在仓库根目录运行以下检查。构建脚本只复制 Git 跟踪的文件，输出目录需为新目录。

```bash
go test ./plugins/desktop-browser/... ./plugins/http/handlers ./cmd/grasp
work="$(mktemp -d)"
python3 scripts/build-profile.py full --verify --output "$work/full"
python3 scripts/build-profile.py without-desktop-browser --verify --output "$work/chat"
```

要在无桌面产品中检查浏览器页面，可为上面的无桌面构建增加 `--smoke`。它需要 Docker、PostgreSQL 16 镜像、Moto Server 和 Playwright Chromium。浏览器用例在删去桌面插件的源码目录运行，使用会话和应用响应夹具。服务端的聊天分发和应用代理由 Go 测试独立检查。

在独立的空白 Chromium 实例上打开本机调试端口后，可在仓库根目录检查授权、真实 CDP 连接和停止。`TestDesktopBrowserControl` 在无外部浏览器时也会经过登录、真实资源池解析、Browser 流和 Rod，用受控 CDP 响应核对选页、断线重连与停止后拒绝导航。以下实测用本地 WebSocket 上游提供 RFB 标识和音频帧，将 `TEST_POSTGRES_DSN` 指向隔离的本地 PostgreSQL 测试库。双 Server 测试会共用同一临时 schema、登录态和测试 Gateway。

```bash
PREVIEW_DESKTOP_CDP=127.0.0.1:9222 go test ./cmd/grasp -count=1 -run '^TestDesktop(ConnectionAndStop|AcrossServers|ReconnectAfterManualStop)$'
PREVIEW_DESKTOP_LIVE=1 go test ./plugins/desktop-browser/browser -count=1 -run '^TestPlan_g2_liveContentCoversXvfb$'
```
