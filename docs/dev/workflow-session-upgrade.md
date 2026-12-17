# 工作流会话版升级与回滚手册

适用于合入 [#1723](https://github.com/cocofhu/grasp/pull/1723) 的版本。首次启动会修改数据库。**升级前必须备份数据库，并备份同一时刻的附件与文件存储。** 如果备份无法在隔离环境中恢复，请先停止升级。

## 影响范围

- 未结束的旧引擎运行会标为已取消。已结束的结果保持原样。升级和删除工作流都会保留旧运行、节点执行历史和产物。旧运行不能修改、取消或续跑。会话版运行按各自保存的执行版本继续。
- 如需清理旧记录，管理员可在运行列表或详情中逐项删除已结束的旧运行。旧数据缺少可验证的会话发起人，普通成员不能删除。删除会记入审计，按现有运行删除规则清理节点历史、变量和当前产物。历史修订、交付记录和已有备份有独立的保留范围。
- 升级移除 `gates`、`react_conversations`、`gate_share_links`、`gate_share_nonces`、`gate_share_preview_tickets` 和 `gate_share_visitor_conversations`。旧审批内容、旧节点对话和访客记录只能从升级前的备份中找回。
- 公开审批和预览分享链接失效。审批收件箱、看板和页面控制入口已移除。发起人和管理员可登录后使用会话中的预览抽屉。
- 旧图包含 `set_var`、`branch`、`human_gate`、`failure` 连线或 `when` 条件时，先在画布中移除不兼容元素。保存、发布和三个启动入口都执行校验。输入节点和评审的通过出口只允许成功连线，未通过出口只允许回退连线。更正工作流后重新发布。
- 保留 `/v1` 的 `waiting_human` 状态值，含义为「等你回复」。外部调用者通知发起人打开运行会话并继续轮询。旧引擎历史运行的取消请求返回 HTTP 403。

## 升级前

1. 在生产只读副本上运行集成 PR 中对应数据库的查询，核对已发布的工作流。在 Ingress 日志中统计近 30 天公开链接的请求量，通知受影响团队。预留维护窗口，先完成待交付任务。
2. 记录部署版本、镜像摘要、实际数据库、文件存储目录和挂载方式。对照 [配置参考](../../server/CONFIGURATION.md) 确认 `GRASP_DB_DRIVER`、`GRASP_DB` 或 `GRASP_DB_DSN`、`GRASP_BLOBS_ROOT`。不要将凭据写入工单或命令历史。
3. 停止外部触发和写入，停止全部旧控制面实例。避免新旧版本同时连接同一个库。确认没有其他写入方，再生成一致的备份。按部署设置下列环境变量，使用独立且受保护的备份目录。
4. SQLite 使用数据库备份接口。MySQL 和 PostgreSQL 使用与实例匹配的原生备份工具。以下三种命令按数据库选择一种。MySQL 使用受保护的客户端配置，PostgreSQL 使用服务配置或本地认证。

```bash
# SQLite
sqlite3 "$SQLITE_PATH" ".backup '$BACKUP/grasp.db'"
sqlite3 -readonly "$BACKUP/grasp.db" 'PRAGMA integrity_check'

# MySQL
mysqldump --defaults-extra-file="$MYSQL_CNF" --single-transaction --routines --triggers "$MYSQL_DATABASE" > "$BACKUP/grasp.sql"

# PostgreSQL
pg_dump --format=custom --file="$BACKUP/grasp.dump" "$PGDATABASE"
```

5. 备份整个附件目录，包含 `payloads`。一并保留部署所用的密钥与配置，按原有安全策略存放。对数据库和附件备份生成校验清单。在隔离目录或临时库中恢复，使用旧版本抽查节点详情和产物正文。

```bash
tar -C "$BLOBS_ROOT" -czf "$BACKUP/blobs.tar.gz" .
(cd "$BACKUP" && sha256sum grasp.* blobs.tar.gz > SHA256SUMS && sha256sum -c SHA256SUMS)
```

## 升级与检查

先部署新版服务端及随附的沙箱运行时包。启动一个实例，等待启动锁内的迁移完成。系统先取消未结束的旧运行，再逐表清理。MySQL 的建表和删表可能分次提交。中断时保留备份，排除故障后用同一版本再启动，检查剩余旧表。出现意外变更时按下节回滚。

```sql
SELECT execution_version, status, COUNT(*) AS runs
FROM runs GROUP BY execution_version, status ORDER BY execution_version, status;

SELECT COUNT(*) AS unfinished_legacy
FROM runs
WHERE execution_version = 0
  AND (status IS NULL OR status NOT IN ('completed', 'failed', 'cancelled'));
```

第二个结果应为 0。核对六张旧表已移除，`embed_tickets` 和 `embed_sessions` 仍存在。抽查历史产物、当前会话和取点标注，再通过手动启动、首页和 API 各发起一次兼容的测试运行。验证评审回退、最终交付及通知。确认无误后恢复其余实例和入口。

## 回滚

1. 停止所有新版实例和写入。保存故障日志，另行封存升级后的数据库和附件。恢复升级前备份会丢失备份时间点之后的写入。核对期间产生的外部 PR，不要重复交付。
2. 在回滚分支用 `git revert -m 1 <#1723 的实际合并提交 SHA>` 回退集成 PR 的 merge commit，按正常 PR 流程审阅、构建和发布。应核对第一父提交为合入前的主干。禁止改写主干历史。保留旧版镜像及对应运行时包用于恢复验证。
3. 校验备份。将数据库恢复到**全新空库或隔离文件路径**，将附件解包到新的空目录。SQLite 使用独立文件路径，避免附带新库的 WAL。按数据库选择一条恢复命令。

```bash
(cd "$BACKUP" && sha256sum -c SHA256SUMS)
tar -xzf "$BACKUP/blobs.tar.gz" -C "$RESTORED_BLOBS_ROOT"

# SQLite
sqlite3 "$RESTORED_DB" ".restore '$BACKUP/grasp.db'"
# MySQL
mysql --defaults-extra-file="$MYSQL_CNF" "$RESTORED_MYSQL_DATABASE" < "$BACKUP/grasp.sql"
# PostgreSQL
pg_restore --exit-on-error --dbname="$RESTORED_PGDATABASE" "$BACKUP/grasp.dump"
```

4. 将回退版本指向恢复的库、附件目录和原有配置。先在隔离环境核对运行状态、六张旧表、节点执行次数、产物内容及旧链接的授权范围。恢复历史状态可能使此前排队的任务重新执行，也可能令未过期的旧分享凭据重新有效。核实交付记录并按需撤销分享后再恢复外部访问。
