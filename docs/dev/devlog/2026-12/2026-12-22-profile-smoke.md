# 2026-12-22（构建后端到端验收）

- 让会话测试通过编译生成的注册入口取得产物服务，GitHub 提示词契约由 GitHub 来源维护。裁剪源代码后仍能运行两轮普通消息、撤权和交接失败回滚测试。
- `scripts/build-profile.py --smoke` 启动独立 Runner 和刚生成的服务端。Web 产品用 Chromium 完成首次安装、重复请求和主要页面验证，无 Web 产品由 HTTP 客户端验证会话、项目和插件路由。CI 用同一矩阵检查四种产物。
- 本地完成 minimal 和 development 的物理裁剪、构建和实际启动验证。GitHub 文本快照对中英文逐字节核对。
