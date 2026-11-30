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

## 部署教程页

首页「连接你的基础设施」和运行时卡片的部署链接原来指向 GitHub 上的 README，改为站内帮助页：

- 新增 `help/deploy-{docker,kubernetes,e2b,cloud}.md`（中英），按部署前确认 → 配置 → 启动 → 网络 → 验收 → 数据与升级组织，末尾保留仓库完整指南的链接。
- 新 Remotion 场景 `Deploy.tsx`：同一套版式（配置文件 → 终端 → 拓扑 → 验收清单）按驱动填内容，渲染为 `deploy-{docker,k8s,e2b,cloud}-{zh,en}.mp4`。
- `home.mjs` 的 `gatewayGuides` 改为站内路由；`gateway.md`、`configuration.md` 里的 README 链接一并改到新页面。

## 合并 main：改用数据库账号

main 合入「数据库账号与全新安装」后，静态账号 `GRASP_AUTH_USERS` 与 E2B `ownerID` 已删除。同步修改：

- `help/security.md`：账号改为安装码 `setup-code` 创建首位管理员、「管理账号」、登录限流与 `trusted_proxies`。
- 三篇部署教程去掉密码哈希和 `auth-users`，加入签发安装码和 `trusted_proxies`、429 排障；E2B 去掉 `ownerID`。
- 快速开始动画第 4 步改为用安装码创建管理员；Docker、Kubernetes、E2B 动画同步更新并重新渲染。
