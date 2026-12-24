# 2026-12-23 插件服务注入与主界面组件归属

- 2026-12-23，修改范围为 `cmd/gen-plugins`、`cmd/grasp`、`internal/buildmanifest`、`internal/archguard`、`plugins` 和 `web`。
- 生成器在构造完成后检查并连接插件声明的接口。HTTP 路由和 MCP 工具可直接使用插件实例。Agent Loop 在恢复前连接项目、会话和沙箱。插件清单持有实际表名，局部架构声明可声明本插件的组合入口。
- 路由归属随插件清单校验。Agent 目录请求、仓库操作和产物工具参数处理由所属插件维护。主界面按注册位置加载引导、通知、项目和会话组件。沙箱容量轮询随设置页卸载。
- 原先在宿主添加同名方法才能让查询服务同时支持两种入口。新示例在独立副本接入 Knowledge，验证同一数据库记录和实例计数器、未授权调用、页面构建及移除后的产品清单。
- 验证覆盖生成器、启动顺序、HTTP 与 MCP 契约、Web 注册和导航、三种数据库结构、Redis 唤醒、集群接管和产品裁剪。复现入口见 `cmd/gen-plugins/testdata/knowledge-example/README.md`。
