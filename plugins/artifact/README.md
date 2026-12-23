# 产物版本与文件交付

[Artifact](plugin.yaml) 把会话生成的文件保存为可查阅和下载的版本，支持通过 MCP 把指定版本发送到回复中。`full`、`headless` 和 `development` 包含该插件，`minimal` 移除它的路由、工具和表注册。

## 注册时有哪些输入和输出

[生成的装配代码](../../cmd/grasp/plugins_gen.go) 从 [Storage](../storage/plugin.go) 取得数据库和文件大小上限，从 [Conversation](../conversation/plugin.go) 取得会话锁。[plugin.go](plugin.go) 在 `Inputs` 中声明这些依赖。数据库按类型匹配，大小和锁分别通过 `storage.max-file-bytes` 和 `conversation.lock-session` 匹配。`Register` 检查数据库和锁，构造一次服务，返回以下两个 `Outputs` 字段。

| 输出 | 谁使用 |
| --- | --- |
| [Outputs.References](../conversation/records/api/attachments/references.go) | Reference 的[产物来源](../reference/parts/artifact/actions.go)用它搜索、固定版本并读取文件 |
| [Outputs.Provider](../conversation/records/api/attachments/plugin.go) | 宿主把文件服务、会话读取和交付能力接入会话与 MCP |

## 追踪文件版本

- 同一产物在不同版本间保留 ID。保存和打开指定版本见[版本服务](internal/app/file_revisions.go)。
- [交付事务](../sandbox/manager/file_delivery.go) 负责将交付回执和原回复的附件一起写入。排查重复发送时，同时核对会话、版本和回执。
- 下载和预览的 HTTP 入口在 [routes](routes/)，工具绑定在 [tools](tools/tools.go)。数据归属和约束见 [MODULE.md](MODULE.md)。

## 验证

在仓库根目录验证缺少必要输入时注册失败，提供数据库和会话锁后两组能力都可用。

```bash
go test ./plugins/artifact -run '^TestProviderRequiresSessionOwner$' -count=1
```
