# 2026-12-02（桌面修饰键卡住导致滚轮切换桌面）

- 日期：2026-12-02
- 范围：`web/src/components/run/NovncPreviewPanel{.vue,.test.ts}`、`sandbox-gateway/sandbox/scripts/vnc-preview.sh`。
- 做了什么：查看器从可输入切回只读前（交还、退出取点、切走页签自动交还），以及焦点离开远程画面时，先调用 noVNC 的 `_keyboard._allKeysUp()` 释放仍按着的键。x11vnc 在有 xdotool（桌面镜像）时加 `-gone`，任一查看器断开就松开 Alt/Ctrl/Shift/Super/AltGr。
- 为什么：用户反馈在沙箱桌面上滚动鼠标会切换 Openbox 桌面。默认 rc.xml 里窗口上只有 Alt+滚轮切桌面，说明 Alt 卡在按下状态。noVNC 1.5.0 的 `viewOnly` setter 先置 `_viewOnly` 再 `ungrab()`，`ungrab()` 里补发的 key-up 被 `sendKey()` 的只读判断丢掉；查看器断开时 x11vnc 也会丢掉刚到达的 key-up，且不会自行松开该客户端按下的键。
- 如何验证：本地 Xvfb + Openbox + x11vnc + websockify + noVNC 1.5.0 实测。经 noVNC 按住 Alt 后切只读或直接断开，Chrome 上的普通滚轮会切换桌面；先释放再切只读、x11vnc 加 `-gone` 后断开，均不再切换。修改后的 x11vnc 启动段在有/无 xdotool 时都能正常启动。vitest `NovncPreviewPanel` 新增两例（未修复时失败），eslint、`vue-tsc --noEmit`、`bash -n`、`shellcheck-error.sh` 通过。
- 未做：断开路径没有在前端补救。前端释放后立即断开，x11vnc 仍会丢掉该 key-up；推迟关闭连接会和 `connect()`/`teardown()` 的重连时序冲突，因此交给 x11vnc `-gone`。非桌面镜像没有 xdotool，也没有 Openbox，不加该参数。
