# 2026-12-01（首页角色不再自动轮换表情）

- 日期：2026-12-01
- 范围：`web/src/components/dashboard/HomeYumeCharacter.vue`、`HomeYumeCharacter.test.ts`
- 做了什么：去掉首页角色每 2～3 秒按 A 方案表情表轮换 12 种表情的环境表演。表情只跟随实时状态：默认 idle，悬停挥手，发送时跳起，45 秒无操作睡着，聚焦输入框时保持 idle。
- 为什么：自动轮换在用户看来是随机切换表情，与当前操作无关（比如突然生气、担心），干扰首页。
- 如何验证：新增回归测试确认长时间无操作仍保持 idle；悬停、聚焦、页面隐藏等测试相应更新。`HomeYumeCharacter`、`DashboardView` 单测、`vue-tsc` 和 eslint 通过。
