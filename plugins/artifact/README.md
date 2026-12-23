# 产物版本与文件交付

[Artifact](plugin.yaml) 把会话生成的文件保存为可查阅和下载的版本，支持通过 MCP 把指定版本发送到回复中。`full`、`headless` 和 `development` 包含该插件，`minimal` 移除它的路由、工具和表注册。

## 注册时有哪些输入和输出

[宿主](../../cmd/grasp/services.go) 在加载扩展前填充 `artifactapi.Inputs`，传入共享数据库、`storage.max_file_bytes` 和锁定会话的函数。[Register](plugin.go) 检查数据库与会话锁后，向两个独立的类型槽提供能力。

| 输出 | 谁使用 |
| --- | --- |
| [References](../../internal/conversationwire/artifact/api/references.go) | Reference 的[产物来源](../reference/parts/artifact/actions.go)用它搜索、固定版本并读取文件 |
| [Provider](../../internal/conversationwire/artifact/api/plugin.go) | 宿主把文件服务、会话读取和交付能力接入会话与 MCP |

## 追踪文件版本

- 同一产物在不同版本间保留 ID。保存和打开指定版本见[版本服务](internal/app/file_revisions.go)。
- [交付事务](../sandbox/manager/file_delivery.go) 负责将交付回执和原回复的附件一起写入。排查重复发送时，同时核对会话、版本和回执。
- 下载和预览的 HTTP 入口在 [routes](routes/)，工具绑定在 [tools](tools/tools.go)。数据归属和约束见 [MODULE.md](MODULE.md)。

## 验证

在仓库根目录验证缺少宿主输入时注册失败，提供数据库和会话锁后两组能力都可用。

```bash
go test ./plugins/artifact -run '^TestProviderRequiresSessionOwner$' -count=1
```
