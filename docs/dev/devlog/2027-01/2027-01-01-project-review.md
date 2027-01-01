# 2027-01-01 项目删除受阻、重命名冲突与归档导航

- 日期为 2027-01-01。
- 范围包括 `plugins/projects/web`、`plugins/sandbox/web`、`plugins/conversation/web/components/shell`、`web/e2e/projects.spec.ts` 和 `cmd/grasp/serverschema`。
- 删除工作区遇到服务依赖时才加载清理操作。沿用删除预览中的工作区 ID 列表，在请求状态前过滤服务。逐个确认移除后重新核对列表，工作区删除仍需用户提交。
- 服务停止后，配置仍会引用工作区。删除弹窗为旧配置保留清理入口，项目页继续隐藏服务页签。
- 重命名冲突后若刷新失败，保留已加载的编辑器。重试只读取最新名称和修订号。归档页允许选回当前项目，并在移动端关闭导航抽屉。
- 将构建标识的匹配条件改为具名常量，保留原有的兼容配对和枚举检查。
- 用 Vitest 验证服务范围、失败重试和修订号，用 Playwright 覆盖桌面与移动端的删除和导航，以及重命名遇到 409 后刷新返回 503 的流程。运行 `internal/enumguard`、`cmd/grasp/serverschema` 和服务依赖测试。
