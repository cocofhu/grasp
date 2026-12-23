# MCP 工具宿主

[MCP](plugin.yaml) 为所有构建配置提供工具发现、会话授权和调用入口。业务插件提供工具描述与实现，MCP 负责将调用交给当前会话有权使用的工具。

## 一个工具如何进入列表

1. 提供方在自己的 `plugin.yaml` 中声明工具名、分组与预设，在 `tools.Bind` 返回对应实现。可参考[会话工具](../conversation/tools/tools.go)。
2. `gen-plugins` 生成[工具绑定表](host/tools_gen.go)。[注册逻辑](host/module.go) 检查数量、名称与顺序，登记完成后冻结列表。
3. [宿主](host/host.go) 根据会话绑定和授权判断工具是否可用。[HTTP 传输](host/http.go) 的计时任务由安装服务调用 `Start` 和 `Stop` 管理。

## 排查工具不可见

先查所选产品中有没有提供该工具的插件，再查[列表逻辑](host/listed.go)和会话授权。注册成功后还要验证直接调用时的授权检查。新增工具时同步维护提供方和[工具契约](api/SEAM.md)，重新运行生成器，保留生成文件可重建。

## 验证

在仓库根目录验证拥有历史记录授权的会话能发现 `get_history`，未授权的会话看不到该工具。

```bash
go test ./plugins/mcp/host -run '^TestHistoryDiscoveryFollowsGrants$' -count=1
```
