# 2027-01-01（小猫用摇尾巴打招呼）

- 日期：2027-01-01
- 范围：`web/src/components/ui/BrandCharacterMark.vue`、`BrandCharacterMark.test.ts`、`web/e2e/yume-motion.spec.ts`、`plugins/page-harness/assets/preview-pick.js`
- 做了什么：侧栏和登录页小猫的待机笑脸改为摇尾巴，单眼张嘴笑改为闭嘴、双眼一起轻眨。悬停时保留圆眼和闭嘴的猫脸。预览聊天浮窗移除两种笑脸，让左右眼共用同一组动画。两处闭嘴路径都用 `stroke-linejoin="round"` 连接两段弧线。
- 为什么：用户不喜欢小猫眯眼或单眼眨眼时张嘴笑。用抬头和摇尾巴保留悬停反馈。原来的描边在嘴巴中间形成了明显的尖角，改用圆角可以保留原有弧度和线宽。
- 如何验证：运行品牌图标、侧栏、登录和预览脚本单测及 `yume-motion.spec.ts`。在 Chromium 中检查侧栏的完整待机顺序和预览浮窗 48 秒循环的关键帧，确认悬停和原笑脸时段的眼睛、嘴型。运行 Web lint、构建和 `TestPageHarnessCanBeOmittedWithWeb`。
