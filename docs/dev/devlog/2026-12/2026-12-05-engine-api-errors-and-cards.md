# 2026-12-05（引擎接口错误、输出卡片与运行轨迹）

- 日期为 2026-12-05。
- 范围涵盖 `engine` 的续跑、确认、复审与澄清会话、访客通道、Live、启动校验、启动模型、运行仓库、门禁与运行产物编辑、标注、接管、输出节点与运行轨迹，`handlers` 的确认与产物编辑错误写出，`models.Graph`，新增 `prompts/locales/<lang>/output.json`、`trace.json`，以及 web 的输出卡片与复审拒绝帧。
- 接口错误改为注册码：被 `errors.Is` 依赖的哨兵（`ErrReviewBusy`、`ErrLiveOpen` 等）保留，类型为 `*apperr.Error`。`ArtifactEditError` 改为包裹 `*apperr.Error` 并保留 `Revision` / `Field`；产物编辑的码改名，避免与 Solo 的 `session_busy` 冲突，前端只按 `artifact_conflict` / `artifact_not_found` 分支，不受影响。接管错误的兜底消息改为英文，界面一直按码显示自己的文案。
- 节点 Agent 已删除的错误既会作为节点失败原因写入，也会从回复接口返回，用 `prompts.APIError` 生成。
- handlers：`writeCodedError` 写出带码错误和附加字段，`writePublicError`、确认接口的 `sandbox_busy` / `clarify_visit_ended`、产物编辑都用它；Live 两个码不再需要单独分支。
- 非 Agent 节点（输入、赋值、分支、人工门禁、输出）没有语言快照，其文字改用 `Graph.LanguageOf`：Agent 节点用自身语言，其他节点用运行的统一语言。上一批里门禁与分支的文字因此在英文工作流中也是英文。
- 输出卡片：`typeTag` 写入 `structured` / `custom` / `markdown` / `failed`，前端 `readOutputCards` 把旧运行的中文类型映射过来；标题、失败标题和原因按运行语言写入。卡片详情的类型标签改用界面文案（`detail*`），修复英文界面显示中文类型的问题。
- 运行轨迹、运行标题（含图片数）、门禁结果、预览问题汇总和外部确认消息按运行或节点语言生成；`finishOpts.resumeDetail` 改为目录键。
- 验证：Go vet、golangci-lint、全量 Go 测试、web 类型检查、eslint 与 vitest；`i18nguard` 基线 `engine` 清零。
