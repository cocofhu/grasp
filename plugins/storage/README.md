# 存储

[Storage](plugin.yaml) 管理数据库连接池和各插件共用的 S3 客户端。启动设置见[部署说明](../../deploy/README.md)，对象用途和备份方法见[文件存储](FILE_STORAGE.md)。

## 启动

[New](service.go) 校验桶、密钥和端点。新安装先在数据库提交安装 ID，再通过条件写入创建 `<prefix>/<tenant>/installation`。安装中断后用同一配置重试。已有安装只校验标记。SQL 提交结果不明时保留标记，以免删掉其他节点已使用的对象。

[Register](plugin.go) 通过 `storage` 提供连接池，`storage.usage` 交付用量事件桶，`storage.ping` 检查数据库。关闭时先停止附件清理，再关闭文件发布和连接池。

## 对象与事务

- [文件负载](filestore/) 在写入 SQL 引用前发布内容。消息、产物、Agent 与 Git 历史使用摘要寻址。按工作区划分的对象可以独立回收。
- [附件](blob/) 在上传前登记清理任务，元数据写入成功才发布。清理器等待上传时限结束，复查元数据后清理未完成上传。
- [对象存储](objectstore/) 实现分段上传、范围读取、按目录列举和条件创建。工作区停止与恢复由 Sandbox 管理。
- SQL 管理所有权、回执与租约。Redis 传递唤醒提示，节点按游标查询已提交的数据。
- 控制器临时盘存放上传暂存和私有检出目录。SQLite 单机部署另行持久化数据库。多节点使用 PostgreSQL 或 MySQL。

## 验证

`go test ./plugins/storage/...` 覆盖命名空间、启动重试、对象与文件契约。安装 `moto[server]==5.2.7` 后运行 `python3 scripts/check-object-store.py`，验证分段上传、跨节点读取、范围访问、归档清理和 Agent 版本恢复。
