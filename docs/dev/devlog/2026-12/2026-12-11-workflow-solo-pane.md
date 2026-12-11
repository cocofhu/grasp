# 2026-12-11 在工作流运行页接入 Solo 窗格

- 日期 2026-12-11
- 范围 `server/internal/handlers`、`server/internal/router`、`server/internal/artifact/httpapi`、`server/cmd/server`、`web/src/components/{run,chat}`、运行页和运行 OpenAPI。
- 两个运行页绑定 `Run.SessionID`。运行详情保留画布、节点日志与详情抽屉。运行窗格通过 composer widget 渲染确认按钮，使用运行当前步骤的确认接口。日常发消息经过引擎的持久化回合队列，产物抽屉按 RunID 读取。
- 工作流的文件读写使用会话当前绑定的沙箱。上传或发送文件时，版本和交付回执带回合与节点访问标识。内容相同的重试复用本回合的版本，后续回合重新产出同一文件时另存一版。
- 会话入口核对会话和运行的双向绑定。发起人使用现有 Solo 接口，管理员以自己的账号留下运行审计。普通成员可读对话和任务用量。工作流权限也校验旧运行接口、产物写入、SSH 之外的终端和桌面入口。关闭活跃工作流会话由引擎取消运行。会话历史跟随运行，保留在运行详情中。
- 将原有 HTTP 对话流和运行 DTO 投影抽到已有 HTTP 模块的内部包，保留原契约和包预算。个人 Solo 组件、测试夹具和契约快照保持原样。
- `TestWorkflowRunSessionReaderAndAdministrator`、`TestWorkflowFileDeliveryVersionsBelongToTheReply` 和 `TestWorkflowPreviewBindingUsesTheCurrentSessionSandbox` 通过 `-race`。`workflow-solo-pane.spec.ts` 验证两个运行页、模型选择、确认流转和只读对话。前端行覆盖率 91.72%。
- Docker 真实 DeepSeek 运行 `run-5577401f` 通过 Solo 消息接口完成六个节点，只用了一个会话、一个沙箱并产出七项产物，运行详情与会话产物抽屉一致。`run-d393cf6c` 对同一请求提交两次，数据库只记录一条属于同一 StateRun 的回执。
