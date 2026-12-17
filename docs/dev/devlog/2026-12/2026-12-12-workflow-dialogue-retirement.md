# 2026-12-12 工作流旧对话与公开授权契约清理

- 日期为 2026-12-12。
- 范围包括 `server/internal/models`、`server/internal/i18nguard`、`server/internal/run/MODULE.md`、`server/openapi`、`web/src/lib/api/generated`、`SECURITY.md` 和 `docs/dev/modules-release-review.md`。
- 删除附属于旧对话和访客会话表的消息类型、历史失败解析和专用时间线投影。保留会话的标注、插话、附件及审计记录，清理失效的中文文本及注释例外。
- 旧人工复审配置不再由服务端处理。同步 OpenAPI 和浏览器类型，更新登录预览授权与回滚注意事项。原模块发布手册仍对应原来的两个版本。
- 检索服务端引用，验证文件回复可通过真实会话消息读回原回合和版本。运行模型、数据库、国际化、枚举、架构和会话测试，使用 OpenAPI 生成工具验证同步状态。
