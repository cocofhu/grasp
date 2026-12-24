# 2026-12-22（编译选择、授权和引用来源）

- 日期：2026-12-22
- 范围：profiles、plugins、cmd/gen-plugins、internal/buildmanifest、MCP、默认助手、Web 及构建检查。
- 做了什么：从编译配置读取插件与来源，按服务依赖排序，在生成代码前拒绝重复提供者、循环、缺失依赖、冲突路由和重复工具。用同一份工具声明生成授权校验、默认授权和 Web 候选。引用按会话、产物、GitHub 分组装配，三类 GitHub 记录共用一个适配包。去掉未知来源回落到 Issue 的处理。
- 为什么：裁剪功能后不应残留授权、工具调用或向未选择来源发出的检索。默认助手逐项声明授权，新增工具不会自动授权。
- 如何验证：运行 go test ./internal/buildmanifest ./cmd/gen-plugins ./internal/archguard ./internal/enumguard ./internal/docguard ./plugins/reference/...。在独立目录选 minimal 并验证 MCP、初始化与处理器，选 development 构建服务端并检查实际检索通道。运行 Web 类型检查、插件边界检查和引用选择器测试。
