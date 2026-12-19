---
title: 在 Agent Studio 编辑智能体
navTitle: Agent Studio
description: 管理 Agent 的工作目录、规则与 skill、MCP、环境变量和能力声明，导入导出 Agent 与团队。
section: use
order: 35
keywords: [Agent Studio, 智能体, AGENTS.md, skill, skills, MCP, mcp.json, 环境变量, 能力, capabilities, 导入, 导出, ZIP, 团队]
---

在「设置 → 智能体」进入 Agent Studio。列表顶部的默认配置提供可继承的模型组、MCP 和共享技能。参见[模型组与智能体](/help/agents-models/)。

## 新建 Agent 或团队 {#create}

- **新建 Agent** 建立一个可配置角色、模型、服务和工具权限的助手。
- **创建 Agent 团队** 使用预置模板一次创建需求澄清、实现、测试评审、交付四位助手。可以分别编辑规则和权限，再在不同会话中选择。

## 工作目录：规则与 skill {#files}

每个会话在沙箱内使用独立的工具配置目录。Agent Studio 的「工作目录」管理助手配置文件，业务代码位于对话选择的工作区。常见的配置文件包括

- `AGENTS.md` 等规则文件，描述角色职责、约束与交付标准；
- `skills/<名称>/SKILL.md`，每个目录对应一个 skill，可在对话中通过 `/skill <名称>` 调用，见 [对话命令](/guide/conversations/#commands)；
- 角色所需的模板、脚本或参考资料，可在线新建、编辑，或右键文件夹上传。

每次在 Studio 中保存或通过 MCP 写入都会生成新版本。右侧「历史」可查看单个文件的版本差异；回滚会将整个工作目录恢复至目标版本，并删除此后新建的文件，原有历史仍会保留并追加一条恢复记录。

## MCP {#mcp}

在 `mcp.json` 中管理当前助手使用的服务。OpenCode 和 Codex 分别使用 `opencode.json` 与 `config.toml`。通过「快捷添加」加入常用服务，例如内置的 `grasp-tool`。请核对继承设置以及当前助手的覆盖项。

`grasp-tool` 的工具和适用范围见[内置 MCP 工具目录](/help/grasp-tool/)。

## 环境变量 {#env}

在助手的环境变量中只保存普通值。在「设置 → 凭据」或「设置 → 仓库」中维护 API Key、Git Token 和 SSH 私钥。

## 授予平台工具 {#capabilities}

添加 `grasp-tool` 后，再为该助手勾选本职工作所需的工具。空的工具授权列表不会自动开放任何平台工具。

- 例如，只负责审阅产物的助手可以使用 `list_artifacts` 和 `read_artifact`。要发送已经保存的产物，还需 `send_artifact`。
- 允许 [`agent_handoff`](/help/grasp-tool/#handoff) 后，助手可以直接在当前或已有工作区启动另一位助手，无需逐次确认。另行允许 `workspace_create` 可创建子工作区。一次调用中创建工作区并派发任务需要同时授予两项权限。
- 授权时同时检查其他 MCP 服务和编码工具的权限。共享沙箱中的终端仍可读写文件，平台工具授权不提供文件系统隔离。

## 导入与导出 {#import-export}

- **单个 Agent** 导出为 ZIP，根目录包含 `agent.json` 与工作目录。仅导出已保存版本，存在未保存修改时会先提示。
- **平台 Agent 包**一次导出全部 Agent。导出包内含环境变量，下载前会弹出确认，请仅分发给可信接收方。
- **导入**时若遇到同名 Agent，可选择覆盖、重命名导入（按 `name_v2` 规则）或取消。任一步骤失败都会整次回滚，不留半成品。
- 仓库内置四个预置角色，在仓库根目录执行 `./agents/pack.sh` 生成 ZIP（英文版加 `--lang en`）后导入，再在 Studio 中指定编码工具与模型组。
