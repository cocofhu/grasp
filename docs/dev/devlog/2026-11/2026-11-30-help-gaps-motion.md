# 2026-11-30（帮助中心补齐存储、安全、API、Agent Studio 与追踪，新增四段动效）

- 日期：2026-11-30
- 范围：`docs/content/help/{storage,security,api,agent-studio,tracking}.md` 及英文页，`docs/content/guide/{solo,concepts,workflows,quick-start}.md`、`docs/content/help/{configuration,sandbox-lifecycle}.md` 及英文页，`docs/motion/src/scenes/{References,Changes,S3Backup,Api}.tsx`，`docs/site/assets/help/video/`
- 做了什么：
  - 逐项对照 `server/CONFIGURATION.md` 与帮助内容，补上缺失的专题：存储与备份（三种数据库与 DSN、凭据加密主密钥、附件目录、工作区归档与 S3 全部字段、AWS 与 MinIO 示例、最小权限、备份恢复与迁移）、账号与安全（部署模式、静态账号与 bcrypt、管理员权限、访问地址、iframe 嵌入、预览与分享链接、上线检查）、工作流 API（Key、五个 `/v1` 接口、请求字段、状态与限制）、Agent Studio（工作目录、规则与 skill、MCP、环境变量、能力声明、对话测试、导入导出）、追踪与审计（看板、通知、产物、用量与单价、审计操作）。
  - Solo 页补对话命令 `/new`、`/compact`、`/skill`；部署配置页补其他平台选项表并链接新专题；生命周期、快速开始和工作流页加交叉链接。
  - 新增 @ 引用、工作区改动、S3 备份和工作流 API 四段中英文 Remotion 动效，放在对应章节开头。
  - 全部动效提速：场景仍按 30 fps 编排，`render.mjs` 先渲染高质量母版，再以 40 fps 重新编码，整体 4/3 倍速且不丢帧。
- 为什么：帮助中心缺少 S3、MySQL/PostgreSQL、账号、部署模式、外部 API、Agent Studio 和审计等说明，交互较多的功能没有动画。
- 如何验证：`npm run build`（50 页，路由、锚点、视频与封面检查通过）；新内容逐条对照 `solobackup/s3.go`、`config/config.go`、`handlers/v1_*.go`、`chatcmd/command.go`、`services/solo_commands.go` 与前端文案；动效逐步骤渲染静帧核对，并从中英文成片抽帧检查文字溢出；在存储页确认视频进入视口自动播放。
