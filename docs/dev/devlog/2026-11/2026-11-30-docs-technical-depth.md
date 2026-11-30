# 文档补技术细节与四段新动画

## 背景

帮助中心多处只讲了操作，缺少实现层面的规则（工作流如何路由与回滚、Git 凭据如何进入沙箱、模型如何确定），应用预览也没有独立页面和动画。

## 改动

- 新增 Remotion 场景 `Preview`、`GitAuth`、`ModelChain`、`FirstRun`，渲染为 `docs/site/assets/help/video/{preview,gitauth,modelchain,firstrun}-{zh,en}.mp4` 及海报。
- 新页面 `help/preview.md`（中英）：`set_preview` 规则与 `$PREVIEW_PORT`、三种打开方式、取点反馈、`page_*` 页面操作、Live 候选、访客分享。
- `guide/workflows.md`：节点类型、连线与具名出口、`when` 条件语法（解析失败按不满足）、失败处理顺序（rollback → failure → 自动重试）、检查点快照与携带变量、变量与节点时限。
- `help/repositories.md`：凭据目录 `~/.grasp/git-credentials/`、按仓库 URL > 主机 > 通用 SSH 选身份且不换号重试、known_hosts 必填、每次启动清理上个节点凭据。
- `help/agents-models.md`：一轮对话的模型确定顺序，切换模型组时同沙箱重启 Agent 进程、不重新克隆。
- `guide/first-run.md` 嵌入首次引导动画；`gateway.md`、`concepts.md` 链到新页面。

## 备注

调研中发现早先笔记里「Token 写入 `~/.git-credentials`」是单独运行镜像时的旧路径，平台运行时走 Git catalog 与凭据助手，动画和文档按后者编写。
