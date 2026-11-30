---
title: 在 Agent Studio 编辑智能体
navTitle: Agent Studio
description: 管理 Agent 的工作目录、规则与 skill、MCP、环境变量和能力声明，测试对话，导入导出 Agent 与团队。
section: use
order: 35
keywords: [Agent Studio, 智能体, AGENTS.md, skill, skills, MCP, mcp.json, 环境变量, 能力, capabilities, 导入, 导出, ZIP, 团队]
---

在侧栏打开「智能体」进入 Agent Studio。列表顶部是**默认配置**，其他 Agent 可以继承它的模型组、MCP 和共享 skill；被工作流使用的 Agent 不能删除或重命名。模型组的绑定方式见[模型组与智能体](/help/agents-models/)。

## 新建 Agent 或团队 {#create}

- **新建 Agent**：创建一个绑定到当前工作区的空白 Agent，适合 Solo 或单个工作流节点。
- **创建 Agent 团队**：填写团队名、命名前缀、MCP 和环境变量，确认后按参考编制一次创建 4 名工程师 Agent（需求澄清、实现、测试评审、交付），默认带上 grasp-tool。

## 工作目录：规则与 skill {#files}

「工作目录」是这个 Agent 的配置目录，运行时写入沙箱里所选编码工具的配置根（例如 `/root/.claude`、`/root/.codex`）。常见内容：

- `AGENTS.md` 等规则文件，描述角色、约束和交付标准；
- `skills/<名称>/SKILL.md`，一个目录一个 skill，可以在对话里用 `/skill <名称>` 调用，见 [Solo 对话命令](/guide/solo/#commands)；
- 角色需要的模板、脚本或参考资料，可以新建、编辑，也可以右键文件夹上传。

每次在 Studio 保存或通过 MCP 写入都会留下版本。右侧「历史」可以看某个文件的版本差异，回滚会把整个工作目录恢复到那个版本，之后新建的文件会被删除，原历史保留并多一条 restore 记录。

## MCP {#mcp}

整份 `mcp.json` 由你维护，运行时写入配置根并在会话里注入；OpenCode 和 Codex 会转成各自的 `opencode.json`、`config.toml`。新建 Agent 默认带平台的 grasp-tool，工作流角色通常都需要它，用来读写产物、提问和登记预览。共享 Agent 默认还带 `chrome-devtools`，用于操作沙箱里的浏览器。可以用「快捷添加」加回常用条目，也可以同名覆盖继承来的条目。

## 环境变量 {#env}

普通环境变量会注入这个 Agent 的沙箱，值里可以引用运行级变量和全局变量 `${vars.<名字>}`。API Key、Git Token、SSH 这类密钥**不能**放在这里，只能在「设置 → 凭据」或「设置 → 仓库」配置；`GITHUB_TOKEN`、`GITLAB_TOKEN` 会被拒绝。

## 能力：在工作流里能做什么 {#capabilities}

工作流节点只能使用声明了能力的 Agent，否则运行会报「Agent 未声明能力」。能力对所有用到这个 Agent 的节点生效：

| 项目 | 作用 |
| --- | --- |
| 交互方式 | **自动**：一次跑完，中途不问人；**澄清**：与人多轮对话，人确认后结束 |
| 复审 | 跑完后进入人工复审，会话保持在线，可以按批注继续修改；澄清模式不能再开复审 |
| 读取产物 | Agent 能通过 `list_artifacts` / `read_artifact` 看到哪些上游产物 |
| 写入产物 | 勾选后获得对应的 `set_*` 工具；必写产物没有写出时节点判定失败。带判定的产物让节点有「通过 / 不通过」两个出口 |
| 平台工具 | 额外授权的 grasp-tool 工具 |
| 最多催促轮数 | 计划没完成时最多再催几轮，默认 3 |

保存后，节点下次开跑（包括续跑）生效，已经在复审中的不受影响。

## 对话测试 {#test}

「对话测试」在真实沙箱里用当前配置跟 Agent 对话，适合在接入工作流前检查规则、skill、MCP 和模型组是否按预期工作。

## 导入与导出 {#import-export}

- **单个 Agent** 导出为 ZIP，根目录有 `agent.json` 和工作目录。只导出已保存的版本，有未保存修改时会先提示。
- **工作区 Agent 包**一次导出全部 Agent。包里含环境变量，下载前会确认，只发给可信的接收方。
- **导入**时遇到同名 Agent，可以覆盖、重命名导入（按 `name_v2` 规则）或取消。任何一步失败都会整次回滚，不会留下半成品。
- 仓库自带四个预置角色，在仓库根目录执行 `./agents/pack.sh` 生成 ZIP 后导入；导入后在 Studio 里选好编码工具和模型组。
