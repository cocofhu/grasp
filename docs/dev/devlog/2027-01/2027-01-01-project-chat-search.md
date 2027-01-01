# 2027-01-01 在当前项目中查找并预览会话

- 日期为 2027-01-01。
- 范围包括 `plugins/conversation/`、`plugins/agent-loop/execution/session/`、`plugins/http/handlers/`、`plugins/projects/web/contracts/ProjectTree.vue`、`web/src/` 和 `web/e2e/projects.spec.ts`。
- 在「新需求」旁增加独立的查找窗口，复用侧栏悬停动效、滚动条和 Chat 消息组件。点击或使用方向键选中会话，输入和切换时取消旧请求。窄屏分步显示结果与预览。
- 消息正文存放在文件存储中。服务端按会话列表的授权范围分页读取已发布的正文，排除队列和系统记录。预览按消息编号读取附近的记录，避免逐页回读整个会话。
- 验证覆盖 HTTP 查询、共享权限撤销、游标分页、历史定位、输入防抖、过期响应和失败重试。桌面 Chromium、移动 Chromium 和移动 WebKit 均验证了新窗口和原有运行中筛选。三种数据库的结构快照保持一致。
