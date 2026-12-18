---
title: 文件夹与会话接口
navTitle: 会话 API
description: 查看客户端怎样创建目录、确认交接、核实消息送达状态与检查仓库差异。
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
| `POST /folders/{folderId}/spaces/{spaceId}/retry` | 重试失败仓库，保留成功的工作树。 |
| `POST /folders/{folderId}/spaces/{spaceId}/review` | 检查指定仓库的来源、目标和差异。 |
| `POST /folders/{folderId}/spaces/{spaceId}/merge` | 核对已审查的分支和提交后执行单仓合并。 |

对同一个创建请求重试时，保留原来的 `requestId`。即使收到 HTTP 200，也要检查各个仓库是否准备好。合并前如果任意一端已有新提交，请重新审查。参见[文件夹与子工作区](/guide/workspaces/)。

## 交接与消息送达 {#handoff}

以下路径相对于 `/api/solo/sessions/{id}`。提议属于来源会话，发送消息和查询回执使用实际收件会话的 ID。

1. `POST /proposals` 创建交接或子工作区提议。`GET /proposals` 查看该会话的提议。
2. 用户核对后调用 `POST /proposals/{proposalId}/confirm`，或对未处理的提议调用 `POST /proposals/{proposalId}/cancel`。确认交接会准备目标会话，消息仍是草稿。
3. 用户发送时，用单独的 `clientMessageId` 调用 `POST /turns`。如果连接中断，先查 `GET /receipts/{clientMessageId}`。未确认送达时保留草稿，避免重复发送。
4. `GET /artifacts` 和 `GET /preview` 查询指定会话的产物与预览。`GET /changes` 展示该会话所在工作区的文件变化，同目录内其他会话的改动也可能出现。
