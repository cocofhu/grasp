---
title: 文件夹与会话接口
navTitle: 会话 API
description: 查看客户端怎样创建目录、跟踪交接、核实消息送达状态与检查仓库差异。
section: use
order: 25
keywords: [API, OpenAPI, 文件夹, 会话, 消息回执, 子工作区, 交接]
---

以下接口供已登录的 Grasp 客户端调用。请求使用当前账号的登录会话，接口前缀为 `/api`。不要把登录 Cookie、沙箱令牌或凭据发给其他人。请求字段与响应结构见[服务端 OpenAPI 定义](https://github.com/cocofhu/grasp/tree/main/server/openapi)。

## 选择工作位置 {#folders}

| 请求 | 作用 |
| --- | --- |
| `GET /folders` | 列出当前账号的文件夹、个人空间和工作区。不会启动沙箱。 |
| `POST /folders` | 创建文件夹和默认工作区。仓库列表可以为空。 |
| `POST /folders/{folderId}/spaces` | 准备一个子工作区。逐一检查仓库结果和 `ready` 字段。 |
| `PATCH /folders/{folderId}/setup` | 为文件夹内的 `projectId` 设置 `script`。空脚本可停用后续执行。 |

以下路径相对于 `/api/folders/{folderId}/spaces/{spaceId}`。

| 请求 | 作用 |
| --- | --- |
| `POST /retry` | 发送 `{}` 重试全部失败项，用 `repos` 选择要重试的仓库，或用 `exclude` 排除失败的项目编号。已准备好的工作树会保留。 |
| `POST /setup` | 指定 `projectId`，在已签出的子工作树中重试失败的初始化。已成功或正在执行的脚本不会重复运行。 |
| `POST /review` | 指定 `projectId` 和 `targetId`。可先用 `summaryOnly: true` 查询状态，再获取完整差异供审查。 |
| `POST /merge` | 提交相同的项目、目标和已审查的 `branch`、`targetBranch`、`headSha`、`targetSha`，在本地合并单个仓库。 |
| `PATCH /visibility` | 设置 `hidden`，隐藏或恢复显示子工作区。 |
| `GET /removal-preview` | 列出当前工作区及其下级的全部对话。删除时可传入核对过的 `expectedSpaceIds`。永久删除对话时传入所选工作区的 `expectedSessionIds`，列表有变化会暂停删除。 |
| `POST /delete` | 移除工作树并保留分支。默认将直接下级移至文件夹顶层，对话保留为只读历史。可分别指定 `deleteChildren` 和 `deleteSessions` 一并删除下级或对话。 |

同一个创建请求重试时，保留原来的 `requestId`。即使收到 HTTP 200，也要检查各个仓库的状态。工作区就绪时，仍可能有可选仓库失败或初始化脚本正在运行。合并前任意一端的分支或提交改变，都要重新审查。参见[文件夹与子工作区](/guide/workspaces/)。

## 交接与消息送达 {#handoff}

`POST /api/solo/sessions` 创建空会话。获授权的 [MCP 交接工具](/help/grasp-tool/#handoff) 可以直接开启独立会话并发送首条消息。以下路径相对于 `/api/solo/sessions/{id}`，请使用实际收件会话的 ID。

1. 用户每次发送时，用单独的 `clientMessageId` 调用 `POST /turns`。如果连接中断，先查 `GET /receipts/{clientMessageId}`。未确认送达时保留草稿，避免重复发送。
2. `GET /artifacts` 和 `GET /preview` 查询指定会话的产物与预览。`GET /changes` 展示该会话所在工作区的文件变化，同目录内其他会话的改动也可能出现。
