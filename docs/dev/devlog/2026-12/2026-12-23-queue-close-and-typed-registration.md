# 2026-12-23 跨节点关闭会话与插件装配收尾

- 范围包括 `plugins/agent-loop/execution`、`plugins/conversation/records`、`plugins/conversation/web`、`kernel/registry` 及插件文档。
- 用户关闭会话时可能持有其他节点改序前的等待队列。本地取消和关闭都先校验队列版本，再选择本地或远端处理路径。入队失败后的回执确认独立在 `resolveAdmissionError`，保留提交不确定时的附件。
- 选装服务已经通过 `Outputs` 和 `Bindings` 接入消费者，移除仅在内核自身测试中使用的 `Slot` 和两份发布缓存。宿主继续校验注册顺序、重复名称、批次重入与失败后禁止启动。会话预览测试在检查弹窗前等待插件的异步导入完成。
- `7b2346395` 的预览路由测试使用固定的示例子域名。`.gitleaksignore` 仅登记该提交、路径、规则和行号的指纹。
- 验证包括改序后关闭的失败复现和三轮复测，SQLite、MySQL 和 PostgreSQL 的创建预留、发布回滚与删除后重试，内核生命周期、实际插件装配、会话预览和 Chromium 图标交互。
