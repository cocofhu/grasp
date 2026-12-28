# 2026-12-26 独立选择沙箱桌面

- 日期 2026-12-26，范围为 #1832 的桌面服务、HTTP 路由、产品装配和 Web 资源入口。
- 原先执行循环直接创建浏览器，未提供桌面的产品也会带入 CDP 依赖和查看设置。现在 `desktop-browser` 读取 `plugins.desktop-browser`，在项目对账后启动服务。停止时取消显示任务、断开查看和音频连接、解除 MCP 显示绑定。执行循环继续管理应用登记和代理。
- 桌面插件挂载 VNC、音频、状态、控制及剪贴板读写六条路由。沿用 HTTP 的登录、来源和项目归属检查。Gateway 的通道保持不变。
- Web 按选择注册桌面组件与请求。省略插件时，控制台和会话隐藏桌面入口，端口预览使用原应用代理，独立域名保留新窗口入口。
- 在仓库根目录运行 `go test ./plugins/desktop-browser/... ./plugins/http/handlers ./cmd/grasp`。生产路由测试用登录 Cookie 检查 401、404、101 和停止后的 503。设置 `PREVIEW_DESKTOP_CDP` 为独立本机 Chromium 的调试地址后，`TestDesktopConnectionAndStop` 还会校验就绪消息、本地测试上游的 RFB 帧和停止原因。应用登记在手动停止前后均可访问。
- 分别在新目录构建 `full` 和 `without-desktop-browser`，命令见[插件说明](../../../../plugins/desktop-browser/README.md)。用 `profile.json` 对比路由，用 `packages.txt` 核对服务端依赖。无桌面产品的浏览器测试覆盖发送消息、隐藏桌面入口和点击代理应用内的按钮。
- 合入 release 的设备登录和工作区差异路由后重新生成。full 与无桌面产品分别包含 210 和 204 条路由、901 和 879 个 Go 包。减少的 22 个包均为桌面插件、Rod 及其依赖。两种产品均通过本地 PostgreSQL、Runner 和浏览器的 12 页冒烟。无桌面会话页面用配置好的测试模型发送消息，点击代理应用按钮并确认未发起桌面请求。
- 将页面显示、取点和导航接口分组，控制台与沙箱管理接口分组，删除旧浏览器路径的接口长度豁免。
- 合入 #1899 后，HTTP 同时保留可选的 `VNCPreview`、`Search` 和 `handlers.SessionArtifacts`。重新生成后，full 与无桌面产品仍为 210 和 204 条路由，Go 依赖分别为 900 和 878 个包。
- 复审中拆分了连接测试的搭建、握手和读帧逻辑。按 CI 的 `profiles/minimal.yaml` 重新生成服务后，处理器测试验证桌面入口返回 404，未升级连接或触发桌面操作。共享的配置包和来源校验继续运行。Web 按 `web-without-extensions.yaml` 检查资源卡、控制台、沙箱链接与文案，独立的桌面组件测试使用插件自己的语言包。
- HTML 预览和桌面面板共用 `common.htmlPreview` 的中英文取点按钮文案，桌面专用文案仍由插件提供。标签从内存和 `sessionStorage` 读取时均过滤不可用的浏览器和电脑标签。原先激活的桌面标签不可用时回到网格，保留日志、应用和产物标签。
- 在移除桌面插件的产品源码中进入 `web/`，运行 `npx vitest run HtmlPreview.test.ts reactArtifactPreview.test.ts`。页面复现时执行 `npx vite --config vite.e2e.config.ts`，打开 `/artifacts-page-version.html?scenario=single`。分别用中文和英文点击两次取点按钮，检查文字、提示和按下状态。
