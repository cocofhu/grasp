---
title: 在 Agent Studio 编辑智能体
navTitle: Agent Studio
description: 管理 Agent 的工作目录、规则与 skill、MCP、环境变量和能力声明，测试对话，导入导出 Agent 与团队。
section: use
order: 35
keywords: [Agent Studio, 智能体, AGENTS.md, skill, skills, MCP, mcp.json, 环境变量, 能力, capabilities, 导入, 导出, ZIP, 团队]
---

在「设置 → 智能体」进入 Agent Studio。列表顶部是**默认配置**，其他 Agent 可以继承它的模型组、MCP 和共享 skill；被工作流引用的 Agent 不能删除或重命名。模型组的绑定方式见[模型组与智能体](/help/agents-models/)。

## 新建 Agent 或团队 {#create}

- **新建 Agent**：创建一个绑定到当前工作区的空白 Agent，适合 Solo 或单个工作流节点。
- **创建 Agent 团队**：填写团队名、命名前缀、MCP 和环境变量，确认后按预置角色模板一次创建 4 名工程师 Agent（需求澄清、实现、测试评审、交付），默认启用 grasp-tool。

## 工作目录：规则与 skill {#files}

「工作目录」是该 Agent 的配置目录，运行时会写入沙箱内所选编码工具的配置根目录（如 `/root/.claude`、`/root/.codex`）。常见内容包括：

- `AGENTS.md` 等规则文件，描述角色职责、约束与交付标准；
- `skills/<名称>/SKILL.md`，每个目录对应一个 skill，可在对话中通过 `/skill <名称>` 调用，见 [Solo 对话命令](/guide/solo/#commands)；
- 角色所需的模板、脚本或参考资料，可在线新建、编辑，或右键文件夹上传。

每次在 Studio 中保存或通过 MCP 写入都会生成新版本。右侧「历史」可查看单个文件的版本差异；回滚会将整个工作目录恢复至目标版本，并删除此后新建的文件，原有历史仍会保留并追加一条恢复记录。

## MCP {#mcp}

整份 `mcp.json` 由你维护，运行时写入配置根目录并注入会话；OpenCode 和 Codex 会自动转换为各自的 `opencode.json` 与 `config.toml`。新建 Agent 默认包含平台的 grasp-tool，工作流角色通常依赖它读写产物、发起提问和登记预览。默认配置还会附带 `chrome-devtools`，用于操控沙箱内浏览器。可使用「快捷添加」补回常用条目，也可以用同名条目覆盖继承来的配置。

## 环境变量 {#env}

普通环境变量会注入该 Agent 的沙箱，取值支持引用运行级变量与全局变量 `${vars.<名称>}`。API Key、Git Token、SSH 私钥等敏感凭据**不能**配置在此处，应在「设置 → 凭据」或「设置 → 仓库」中维护；`GITHUB_TOKEN` 与 `GITLAB_TOKEN` 会被直接拒绝。Agent 干活需要的账号密码、API Key、配置文件和 SSH 私钥请保存为 [Agent 凭据](/help/agent-credentials/)：它们加密保存、按需取用，每次取用都有记录。

## 能力：在工作流中的权限边界 {#capabilities}

工作流节点只能使用声明了能力的 Agent，否则运行会报「Agent 未声明能力」。能力声明对所有引用该 Agent 的节点生效：

| 项目 | 作用 |
| --- | --- |
| 交互方式 | **自动**：单次连续执行，中途不中断询问；**澄清**：与人多轮对话，经人工确认后结束 |
| 复审 | 执行完成后进入人工复审，会话保持在线并可按批注继续修改；澄清模式不能同时开启复审 |
| 读取产物 | Agent 可通过 `list_artifacts` / `read_artifact` 访问的上游产物范围 |
| 写入产物 | 勾选后授予对应的 `set_*` 工具；必写产物未写出时节点判定失败。带判定的产物会为节点提供「通过 / 不通过」两个出口 |
| 平台工具 | 额外授权的 grasp-tool 工具。「取用凭据」授予 `list_credentials`、`use_credential` 与 `get_totp`，节点可以取用工作区共享的 [Agent 凭据](/help/agent-credentials/#use)；默认不授予 |
| 最多催促轮数 | 计划未完成时最多追加催促的轮数，默认 3 |

保存后在节点下次启动（含续跑）时生效，已在复审中的节点不受影响。

## 对话测试 {#test}

「对话测试」在真实沙箱中以当前配置与 Agent 对话，便于在接入工作流前验证规则、skill、MCP 与模型组是否符合预期。

## 导入与导出 {#import-export}

- **单个 Agent** 导出为 ZIP，根目录包含 `agent.json` 与工作目录。仅导出已保存版本，存在未保存修改时会先提示。
- **工作区 Agent 包**一次导出全部 Agent。导出包内含环境变量，下载前会弹出确认，请仅分发给可信接收方。
- **导入**时若遇到同名 Agent，可选择覆盖、重命名导入（按 `name_v2` 规则）或取消。任一步骤失败都会整次回滚，不留半成品。
- 仓库内置四个预置角色，在仓库根目录执行 `./agents/pack.sh` 生成 ZIP 后导入，再在 Studio 中指定编码工具与模型组。
