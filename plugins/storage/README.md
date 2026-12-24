# 存储

所有构建配置都通过 [Storage](plugin.yaml) 打开当前安装的数据库连接池，管理消息负载、附件和沙箱恢复点。业务插件通过各自的 `schemas` 声明表模型，Storage 负责执行所选产品的数据库初始化。

[Register](plugin.go) 是基础服务的第一个入口。`Inputs` 接收上下文、[存储配置](settings/settings.go)和建库选项。`Outputs` 暴露 `storage` 服务、数据库连接池、附件与备份存储。Identity 通过 `storage.blobs-root` 获取令牌账本的根目录。HTTP 使用 `storage.ping` 检查连接，产物和工作区改动通过 `storage.max-file-bytes` 接收大小上限。拿到服务后立即用 `env.OnStop` 登记关闭动作，下游启动失败也会回收连接池。

## 启动与资源归属

1. [进程入口](../../cmd/grasp/main.go) 把选定的表模型和新安装需要检查的目录传入 `Options`。
2. [New](service.go) 检查已有卷的安装标识，通过 [数据库模块](database/) 打开连接并校验目录归属。节点加入已有安装时，挂错数据卷会使启动失败。
3. 业务插件通过 `Database()` 取得共享连接。`Blobs` 给附件读写使用，`Backups` 给沙箱备份与恢复使用。依赖方退出后，`Service.Close` 统一关闭连接池。

首次安装要求应用数据目录为空。服务先在数据库保存待完成的安装标识，再持有安装锁为各卷写入 `.grasp-tenant`。如果绑定卷或更新数据库失败，服务会重新取得安装锁。只有确认原安装仍未完成，才会回收本次创建且仍指向同一文件的标记。其他节点已完成安装或无法查证时，保留标记。

进程中断后可以用原数据库和原卷重启。服务核对表结构与安装标识，未完成的安装只接纳指定卷根目录下属于同一安装的标记。写入中断留下的临时文件需同时通过路径、安装标识、权限和内容检查才会清理。包含其他文件的目录仍会导致启动失败。已完成的安装始终要求各卷标记齐全。

## 文件存到哪里

- 重新打开已有 SQLite 数据库时，服务在数据库同级的 `backup/` 目录保存快照。文件名包含安装标识与数据库文件名共同生成的摘要。每个安装的每个数据库文件独立保留最近三个快照。没有归属信息的历史快照会保留，恢复到新文件名后独立轮转。
- [消息负载](filestore/) 使用 `storage.blobs_root` 下的 `payloads` 目录。
- [附件](blob/) 默认使用 `storage.blobs_root` 下的 `attachments/<安装标识>`。恢复点使用 `sandbox_backup.local_dir` 下的安装目录，未指定时使用 `storage.blobs_root` 下的 `backups/<安装标识>`。
- 开启 `storage.s3` 后，[对象存储](objectstore/) 在同一个桶中为附件和恢复点分别划分前缀。切换后仍需保留消息负载目录。
- S3 附件上传失败时，Storage 会立即尝试删除本次上传的正文和元数据，同时在 `storage.blobs_root/attachment-cleanup` 下按安装和存储位置记录未发布的附件 ID。服务启动时和运行期间每五分钟检查一次，记录满五分钟后再次删除，失败时保留到下一轮。关闭服务会停止清理任务。

## 存储边界与错误

存储插件向服务端提供连接池和文件存储，不直接注册浏览器页面或 HTTP 路由。读取附件的公开契约在 [HTTP](../http/openapi/paths/http.yaml)，产物版本和下载在 [Artifact](../artifact/openapi/paths/artifact.yaml)。修改存储层的错误语义时，同步维护[错误分类](errors.yaml)和[面向用户的说明](locales/)。修改底层存储实现时，调用方继续使用 `Outputs` 暴露的能力。

## 边界与评审

区分“怎样持久化”和“什么状态可以写入”。连接和事务由 Storage 管理，业务字段、锁定条件和记录保留规则由各自插件决定。新增一张业务表时，检查能否仅由所有者登记模型，再由生成器汇总到产品。插拔某个业务插件不应要求 Storage 导入它的模型。

## 验证

在仓库根目录验证共享连接池的关闭行为，以及节点加入时对已有卷的检查。

```bash
go run ./cmd/gen-errcodes -check
go test ./plugins/storage -run '^TestStorageOwnsOnePoolAndItsFiles$' -count=1
```
