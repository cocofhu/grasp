# 2026-12-14 兼容旧版排队确认，核实沙箱清理写入

- 范围包括 `server/internal/engine/internal/sessionexec`、`server/internal/solo/internal/store`、`server/internal/sandbox/internal/store` 和 `server/internal/soloflow/session`。
- 旧版确认可能排在尚未结算的首条消息后面。若首条消息未派发，先拆出排队确认里的确认指令，再移交节点任务和图片，避免把确认文字当成已有任务。
- 关闭会话没有更新记录时保留关闭请求。写入沙箱清理标记影响零行时，回读区分沙箱已删除、标记已存在和标记未写入三种情况。已标记的沙箱继续释放，写入未生效时由工作流重试。
- 用旧版队列和 SQLite 触发器复现任务丢失、关闭写入无效和清理标记写入无效。修复后验证任务与图片转交、重复关闭和配额释放。
