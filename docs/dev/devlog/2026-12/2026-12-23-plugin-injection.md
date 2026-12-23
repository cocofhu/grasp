# 2026-12-23 按插件声明装配依赖和启动任务

- 日期为 2026-12-23。
- 范围包括 `cmd/gen-plugins`、`cmd/grasp`、`internal/buildmanifest`、`internal/featurewire`、`internal/plugintest`、`internal/config`、`kernel/registry`、`plugins/` 和 `scripts/build-profile.py`。
- 功能插件此前依靠宿主预先填写多个类型槽。遗漏输入或顺序错误要等到注册阶段才能发现，生产和测试还要各写一份参数转换。
- 生成器用 Go 语法和类型信息检查 `Inputs`、`Outputs`、`Register` 及来源的 `Install`，按类型或具名能力匹配并合并构建依赖。服务阶段由 Redis 发布通知接口，Conversation 按构建选择接收。项目阶段由 Artifact 向 Reference 的产物来源提供读取接口。工作区改动与测试使用相同的成员过滤逻辑。
- `registry.Env` 按插件名读取启动配置并登记启停步骤。工作区改动可配置清理间隔，默认仍为一分钟。注册来源发生冲突时返回错误。宿主在功能注册全部成功后才连接原有的消费者。
- 生成器测试覆盖冲突、缺失、环、跨阶段依赖、别名、可选依赖、空输出和入口签名。测试还检查每个插件的 README 及相对链接。四种产品在移除未选代码后运行 `internal/plugintest`，并用真实服务和浏览器检查适用的功能。
