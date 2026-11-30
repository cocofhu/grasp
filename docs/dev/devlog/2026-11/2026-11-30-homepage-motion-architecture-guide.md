# 2026-11-30（首页视觉与滚动叙事改版，新增系统架构与模块架构章节）

- 日期：2026-11-30
- 范围：`docs/scripts/home.mjs`、`docs/scripts/home-graphics.mjs`、`docs/site/css/home.css`、`docs/site/js/home.js`、`docs/site/js/home-story.js`、`docs/site/js/runtime-deck.js`、`docs/site/js/gateway-map.js`、`docs/site/js/docs.js`、`docs/site/css/page.css`、`docs/scripts/build.mjs`、`docs/motion/`、`docs/content/guide/architecture.md`、`docs/content/guide/modules.md`、`workflows.md`、`solo.md`、`quick-start.md`、`docs/content/help/gateway.md`、`sandbox-lifecycle.md`、`local-ide.md` 及对应英文页、`docs/site/assets/help/`
- 做了什么：
  - 运行环境图把透镜形「命名网关」换成写明驱动和职责的「沙箱网关」卡片，连线标注控制 API 与会话预览。
  - 首屏加点阵和光晕背景、渐变标题与入场动画；运行环境卡片在可见时每 5 秒轮换，访客操作后停止，轮换不改部署示例的选项卡。
  - 编程工具改为横向滚动的卡片，另有适配展开为居中面板；底部帮助区改为深色收尾面板。
  - Solo 等三章改为固定舞台：画面与文字同时固定，滚动推进章节；Solo 请求随滚动打字并依次完成三步，换章时新画面从底部叠上。章节链接按舞台位置跳转。
  - 帮助中心「开始使用」新增系统架构章节和中英文 SVG 架构图，说明组件、回合流程、连接方向、多网关、运行时包、数据位置和安全边界；另增模块架构章节和模块图，按包列出 `web/`、`server/internal` 四层、sandbox-gateway 与沙箱 backend 的职责和依赖方向。
  - 帮助页图片和动效可点击放大，图片放大后再点切换两倍并定位到点击处，Esc 或点背景关闭。
  - 新增 `docs/motion/` Remotion 工程，为快速开始、工作流、Solo、Agent 回合、传输方式、沙箱生命周期和本地 IDE 渲染中英文 1080p 动效（`site/assets/help/video/`，MP4 与 WebP 封面）。Markdown 中指向 `.mp4` 的图片由构建渲染为循环视频，进入视口才播放，减少动态效果时暂停并显示控件；校验同时检查 `poster`。本地 IDE 的字符示意图换成动效。
- 为什么：原首页的网关图和长滚动难以理解，视觉层次弱；帮助中心缺少把控制面、网关和沙箱放在一起讲清楚的页面。
- 如何验证：`npm run build`（40 页，路由、锚点和资源检查通过）；本地预览在 1280×800 与 390×844 下逐段截图检查首屏、轮换、滚动舞台、适配面板和收尾面板，控制台无报错；在架构页验证放大、两倍定位、Esc 关闭和焦点返回；动效逐步骤渲染静帧核对排版，并从中英文成片抽帧检查文字溢出；在工作流页确认视频进入视口自动播放、放大后同步进度、关闭后恢复播放；架构章节内容对照 `GATEWAY.md`、`sandbox-gateway/gateway/docs/API.md`、`sandbox-gateway/sandbox/README.md`、`CONFIGURATION.md`、`server/internal/router/router.go` 与各包的包注释。
