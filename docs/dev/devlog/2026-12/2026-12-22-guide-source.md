# 2026-12-22（独立引用来源的增删验收）

- `plugins/reference/web`、`web/src/lib/conversation` 和插件 API 为通用候选按注册结果建立搜索状态、标签和菜单，保留各内置来源的专用展示。接口文档与前端类型描述扩展标识和候选字段。
- `scripts/check-reference-source.py` 在独立目录装入 `plugins/reference/testdata/guide`，通过实际生成的 Go 注册表完成作用域检查、去重、固定和读取。输出的 JSON 由真实 Web 选择器、序列化及引用标签测试使用。删掉该来源后，比对 Go 依赖、Web 导入及搜索请求集合。
- 来源增删验证与 24 条相关前端用例通过。CI 将验收步骤放入已有的裁剪构建作业，四种常规产品都没有引入示例。
