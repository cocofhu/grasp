# 2026-12-22（跨节点编辑、回放和共享配置）

- `plugins/agent/catalog` 在共享根目录上串行化写入、重命名、删除和导入，避免多文件保存到两个目录。多个副本需要共享支持文件锁的卷。`plugins/identity/installation` 和 `plugins/sandbox/manager` 通过同一个容量锁更新、读取安装上限，其他节点下次申请即可看到变更。
- `plugins/projects/workspaces` 在单个仓库实际排队时读取并固定初始化脚本，保留已经排队的快照。`plugins/storage/blob` 和 `plugins/agent-loop/execution` 在部分上传失败或确认其他提交获得回执后回收本次新写入的附件。
- `plugins/conversation/queue` 和 `plugins/agent-loop/execution` 对没有执行者的等待队列校验快照、会话版本与工作区。激活与编辑竞争时重新读取。订阅用任务 ID 和执行代次核对缓存。源事件按已写入的连续位置去重，提交结果不明时核对原游标。
- `cmd/gen-plugins` 同时裁剪 OpenAPI 的提交字段、来源、搜索通道和候选类型。用四种构建分别生成两次并检查实际选项。
- 验证覆盖双实例保存与重命名、沙箱限额升降、检出期间改脚本、带附件重试、单名额下跨节点编辑、订阅期间切换任务、重连前丢失首帧或中间帧。SQLite、MySQL 和 PostgreSQL 都验证了日志提交结果不明时的重试，`scripts/check-cluster.py` 要求三个驱动都执行该用例。
