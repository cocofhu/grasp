---
title: 内置 MCP 工具 grasp-tool
navTitle: 内置 MCP 工具
description: 查看 grasp-tool 在工作流和 Solo 中提供的产物、对话、预览与节点工具。
section: use
order: 36
keywords: [MCP, grasp-tool, 工具目录, 产物, 预览, 对话历史, node_complete]
---

`grasp-tool` 是 Grasp 的内置 MCP 服务。每次工作流运行或 Solo 会话都有独立的端点与令牌。新建 Agent 默认包含此预设，Grasp 在运行时填入端点和令牌。可在 Agent Studio 的「MCP」页签通过「快捷添加」恢复预设。[Agent Studio 的 MCP 配置](/help/agent-studio/#mcp)

Agent 可用的工具取决于工作流或 Solo 场景、当前阶段和已授予的能力。以下签名中带 `?` 的参数可省略，完整参数以当前会话的 MCP `tools/list` 返回为准。

## 产物与文件交付 {#artifacts}

| 工具 | 用途 |
| --- | --- |
| `write_artifact(name, content, kind?)` | 保存文本产物并返回 `artifact_id`。省略 `kind` 时按扩展名推断。 |
| `read_artifact(name)` | 按名称读取当前运行中有权访问的产物。 |
| `list_artifacts()` | 列出当前运行中有权查看的产物。 |
| `upload_file_artifact(path, name?)` | 将沙箱工作区的文件导入产物存储，返回产物 ID 和版本。 |
| `send_file(path, name?, caption?)` | 将沙箱工作区的文件作为附件发送到当前对话。 |
| `send_artifact(artifact_id, revision?, caption?)` | 固定版本发送已有产物，省略版本时取当前版本。 |

测试截图可通过沙箱中的 `artifact-upload` 上传，再将产物名填入 `set_test_result` 的 `screenshots[].artifact`。

## 对话、引用与执行记录 {#conversation}

| 工具 | 用途 |
| --- | --- |
| `ask_question(questions)` | 在支持提问的对话中发出结构化单选或多选题，可标记推荐选项。 |
| `ask_form(fields, title?)` | 在 Agent 获得表单能力时收集文本或网址。环境确认节点还需调用 `set_preflight` 保存结论。 |
| `get_history(view?, cursor?, limit?)` | 读取当前 Solo 会话的摘要，或按页获取消息快照。 |
| `read_reference(ref, view?, cursor?, limit?)` | 读取用户明确引用的会话快照或固定版本产物。GitHub 引用返回读取命令。 |
| `list_run_history(all?, only_feedback?, node_id?)` | 查看工作流执行历史，默认聚焦当前阶段的记录和人工反馈。 |
| `get_history_detail(node_id, iteration?, include_log?)` | 查看指定节点执行或门禁的详情。 |

## Agent 凭据 {#credentials}

Solo 会话可以直接使用这些工具。工作流节点须获授「取用凭据」能力，可以取用工作区共享凭据。[Agent 凭据](/help/agent-credentials/#use)

| 工具 | 用途 |
| --- | --- |
| `list_credentials()` | 列出可用凭据的名称、使用说明和公开字段。 |
| `use_credential(id)` | 将凭据写入当前沙箱，返回文件位置和用法。 |
| `get_totp(id)` | 返回登录凭据的当前六位动态码和剩余有效秒数，需要先配置 TOTP。 |

## 结构化工作流产物 {#workflow-artifacts}

Agent 的能力声明决定可写的结构化产物和可读的上游产物。获得工具授权的 Agent 可调用 `update_plan_status(id, status)` 更新计划项进度。[Agent 能力声明](/help/agent-studio/#capabilities)

| 产物 | 写入工具 | 读取工具 |
| --- | --- | --- |
| 需求澄清结论 `clarified_requirement.json` | `set_clarified_requirement` | `get_clarified_requirement` |
| 环境确认清单 `preflight.json` | `set_preflight` | `get_preflight` |
| 调查结果 `research.json` | `set_research` | `get_research` |
| 问题根因 `root_cause.json` | `set_root_cause` | `get_root_cause` |
| 两级计划与设计 `plan.json` | `set_plan` | `get_plan` |
| 实现结果 `implementation_result.json` | `set_implementation_result` | `get_implementation_result` |
| 测试报告 `test_result.json` | `set_test_result` | `get_test_result` |
| 评审结论 `review.json` | `set_review` | `get_review` |
| 合并请求 `merge_request.json` | `set_merge_request` | `get_merge_request` |

## 预览 {#preview}

| 工具 | 用途 |
| --- | --- |
| `set_preview(port?, url?, label?)` | 登记沙箱应用端口或外部 HTTP(S) 地址，端口与地址二选一。 |
| `set_artifact_preview(name)` | 将已保存的产物固定到当前会话或工作流对话的预览区。 |
| `page_state(session_id)` | 读取当前预览页的可见内容和带编号的可操作元素。 |
| `page_click(session_id, index, state_id)` | 点击预览页中指定的元素。 |
| `page_input(session_id, index, state_id, text)` | 填写预览页中指定的输入框。 |
| `page_select(session_id, index, state_id, option)` | 按显示文字选择预览页中的下拉选项。 |
| `page_scroll(session_id, down?, pages?, index?, state_id?)` | 滚动预览页或指定区域。传入 `index` 时须提供 `state_id`。 |
| `live_update(session_id, state, …)` | 在支持 Live 的澄清或复审对话中报告变体处理进度与结果。 |

工作流中的 `page_*` 工具适用于澄清和复审对话，要求使用直连预览，并由用户在对话抽屉开启「允许 Agent 操作页面」。每次调用都要传入本轮提供的 `session_id`。操作元素时传入元素编号，并将最新返回的 `stateId` 作为 `state_id`。[应用预览与 Live](/help/preview/)

## 工作流节点完成 {#node-completion}

Agent 写完节点声明的必需产物后，调用 `node_complete(status, summary?, error?, handoff?, outputs?, checks?)`。存在下游节点时须提供 `handoff`。澄清对话在用户确认流转后开放该工具。

已完成测试或评审的节点以 `success` 结束，未通过的判定记录在测试或评审产物中，供工作流选择出口。节点无法完成工作时使用 `failed`。Grasp 先执行平台默认校验，再执行已配置的业务校验。
