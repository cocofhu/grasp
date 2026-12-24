# 2026-12-20 统一 Go 包内的导入名称，区分配置、交付和引用组件的职责

- 日期为 2026-12-20。
- 范围覆盖 `server/internal/`、`sandbox-gateway/gateway/internal/api/`、`sandbox-gateway/sandbox/internal/provider/`、`web/` 和 `docs/dev/feature-plugins.md`。
- [#1784](https://github.com/cocofhu/grasp/issues/1784) 指出同一 Go 包中的导入名称可能随文件切换含义。MCP 和 HTTP 现在用 `previewapi` 表示注册，用 `previewexposeapi` 表示对外暴露。架构测试按 Go 包检查双向映射，覆盖服务端、内置插件和各自的测试。
- `resident_config.go` 组装参数，`config_home.go` 设置生成目录，`confighome/builder.go` 写入文件，`config_home_sync.go` 处理 SSH 传输。文件交付事务仍由 `FileDelivery.CommitDelivery` 协调。常驻服务事件和逐行 JSON 分别由 `server_events.go` 与 `ndjson_codec.go` 处理。
- 内部用量报告和沙箱实时视图分别命名为 `UsageReport` 和 `ResidentView`。网关将创建请求的转换独立出来。前端的三个引用宿主使用 `Host.vue` 后缀，共用 API 的引用提交类型。关闭插件后仍可阅读引用文字、编辑输入框。
- 验证包括导入检查的失败复现和修复、三种数据库结构快照、用量及网关转换测试、两套事件协议测试、默认与精简构建的引用组件测试，以及浏览器中的引用预览和拖放。
