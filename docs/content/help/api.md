---
title: 项目、仓库与会话接口
navTitle: 会话 API
description: 查看客户端怎样创建项目和工作区、管理侧聊、核实消息送达状态与检查仓库差异。
section: use
order: 25
keywords: [API, OpenAPI, 项目, 会话, 消息回执, 工作区, 侧聊]
---

以下接口供已登录的 Grasp 客户端调用。请求使用当前账号的登录会话，接口前缀为 `/api`。不要把登录 Cookie、沙箱令牌或凭据发给其他人。请求字段与响应结构见[服务端 OpenAPI 定义](https://github.com/cocofhu/grasp/tree/main/plugins/http/openapi)。

## 选择工作位置 {#projects}

| 请求 | 作用 |
| --- | --- |
| `GET /repositories` | 列出可供项目和工作区选择的 Git 仓库。 |
| `POST /repositories` | 用 `name` 和 `repoUrl` 登记仓库。需要授权时加上 `credentialId`。 |
| `GET /projects` | 按创建时间从新到旧列出当前账号的项目和工作区。新账号返回空列表。 |
| `POST /projects` | 创建项目和默认工作区。仓库列表可以为空。检查返回的工作区和各仓库的 `ready` 字段。 |
| `PATCH /projects/{projectId}` | 项目所有者提交 `name` 和项目当前的 `revision` 来重命名项目。若返回 409，重新获取项目并核对名称后再提交。 |
| `GET /projects?creationRequestId={requestId}` | 只查询当前账号这次创建的进度。`projects` 为空列表，`creation` 中的 `ready` 和 `failed` 列出已就绪和失败的仓库 ID。能确定当前检出仓库时返回 `activeRepositoryId`。没有匹配项目时 `creation` 为空对象。 |
| `POST /projects/{projectId}/spaces` | 创建任务和默认工作区，检查返回的 `taskId`、`id` 和 `ready`。 |
| `PATCH /projects/{projectId}/icon` | 用 `type`、`name` 和 `color` 更新项目图标。类型为 `preset`、`icon` 或 `image`，图片传入最大 128 × 128 的 PNG 数据 URL。 |
| `PATCH /projects/{projectId}/setup` | 用 `repositoryId` 指定项目中的仓库，为它设置初始化脚本 `script`。空脚本可停用后续执行。 |

要为新项目选择仓库，先调用 `GET /api/repositories`，把选中仓库的 `id` 填入 `repos` 的 `repositoryId` 字段。下面是 `POST /api/projects` 的示例请求体。新建项目时请替换示例仓库编号并生成新的 `requestId`。

```json
{
  "requestId": "b961114a-3df6-452a-9363-0b56310c0e09",
  "name": "Storefront",
  "repos": [
    { "repositoryId": "31cf4220-7f66-4f92-9062-c96d9a86f59d", "branch": "main" }
  ]
}
```

响应中的 `id` 是项目编号，`defaultSpaceId` 指向项目基础目录。发送新任务的第一条消息时会新建该任务的默认工作区。

以下路径相对于 `/api/projects/{projectId}/spaces/{spaceId}`。

| 请求 | 作用 |
| --- | --- |
| `POST /retry` | 发送 `{}` 重试全部失败项，用 `repos` 选择要重试的仓库，或用 `exclude` 排除失败的仓库编号。默认工作区可改分支或移除全部失败项。只有非默认工作区可指定 `baseRef`。省略字段可保留原值，传入空的 `branch` 可让默认工作区跟随远端默认分支，或让非默认工作区自动取名。已准备好的工作树会保留。 |
| `POST /setup` | 指定 `repositoryId`，在已签出的子工作树中重试失败的初始化。已成功或正在执行的脚本不会重复运行。 |
| `POST /review` | 指定 `repositoryId` 和 `targetId`。可先用 `summaryOnly: true` 查询状态，再获取完整差异供审查。 |
| `POST /merge` | 提交相同的 `repositoryId`、`targetId` 和已审查的 `branch`、`targetBranch`、`headSha`、`targetSha`，在本地合并单个仓库。 |
| `GET /removal-preview` | 查看整个任务或所选独立副本涉及的会话。 |
| `POST /delete` | 移除工作区并保留 Git 分支。删除任务及全部副本时设置 `deleteTask`。 |

设置 `deleteTask: true` 时，用 `expectedSpaceIds` 确认任务包含的全部工作区。对话默认转为只读。设置 `deleteSessions: true` 时要用 `expectedSessionIds` 确认会话清单。收到 HTTP 409 时重新核对影响范围。

同一个创建请求重试时，保留原来的 `requestId`。即使收到 HTTP 200，也要检查各个仓库的状态。工作区就绪时，仍可能有可选仓库失败或初始化脚本正在运行。合并前任意一端的分支或提交改变，都要重新审查。参见[项目与工作区](/guide/workspaces/)。

## 侧聊与消息送达 {#handoff}

`POST /api/conversations` 接收 `projectId` 和 `agentName`。传入任务的默认 `spaceId`，可用 `workspaceMode` 选择共享目录（`inherit`）或独立快照（`isolated`）。根据 `taskId` 归组，按 `spaceId` 判断是否共用文件，根据 `workspaceKind` 标记独立副本。

创建共享侧聊时，把当前会话 ID 填入 `parentSessionId`，同时传入它的 `projectId` 和 `spaceId`，并使用 `workspaceMode: inherit`。主会话需要属于当前用户，正在该工作区运行。加入已有的独立副本时必须提供对应的主会话。新会话有独立的消息记录，不会自动复制聊天内容。

1. 每次调用 `POST /turns` 都必须传入 UUID 格式的 `clientMessageId`，包括插话。新消息使用新 ID，重试时保持原 ID 和原内容。普通入队响应含服务端分配的 `userMsgId` 和排队数 `waiting`。如果连接中断，先查 `GET /receipts/{clientMessageId}`。未确认送达时保留草稿，避免重复发送。
2. `GET /messages` 返回 `messages` 和 `hasMore`，每页按时间从早到晚排列。默认读取最近 20 条，最多 100 条。若 `hasMore` 为真，将本页首条消息的 ID 作为 `cursor` 获取更早的消息。
3. `GET /artifacts` 和 `GET /preview` 查询主会话与侧聊共用的产物以及会话预览。`GET /changes` 展示该会话所在工作区的文件变化，同目录内其他会话的改动也可能出现。

## 会话与沙箱 {#lifecycle}

新建主聊或侧聊时，传入非空 `title` 即可指定名称。省略时，Grasp 会在第一条文字消息开始执行时，取用户正文的首句作为标题，最多 60 个字符。使用 `/skill` 时只取技能名后的正文。只有附件或命令没有正文时先保留默认名称。Grasp 按事件顺序采用 Agent 返回的第一个有效会话名，跳过占位名和首句回显。手动改名后不再自动更新。Grasp 不会额外请求模型起名。

`POST /api/conversations/{id}/close` 只关闭当前会话。用 `POST /api/conversations/{id}/restart` 在原工作区重启已关闭或失败的会话。

同一项目的会话共享一个 `sandboxId`。用 `PUT /api/sandboxes/{sandboxId}/keep-alive` 和 `{"keepAlive":true}` 阻止自动回收。显式停止和唤醒分别使用 `POST /api/sandboxes/{sandboxId}/stop` 与 `POST /api/sandboxes/{sandboxId}/wake`。这些操作影响整个项目。

### 停止指定轮次 {#stop-turn}

用 `POST /api/conversations/{id}/turns/cancel` 停止一轮回复。预览使用 `POST /embed-api/conversations/{sessionId}/turns/cancel`。请求体示例

```json
{"turnId":"7e3d60b0-1bc3-4c6a-b212-091e33fc4131","controlId":"f5cdceb5-063c-4842-8551-68aeecf64c73"}
```

- `turnId` 取用户点停止时这轮的 `userMsgId`。每次新操作生成一个小写 UUID 作为 `controlId`。重试或切换入口时保留两个原值，即使下一轮已经开始。
- 网页也可以通过 WebSocket 在同一组字段上加 `"type":"cancel"`。成功时，发起连接收到私有的 `cancel_ack`，字段与 HTTP 成功响应相同。控制回执不计入消息序号。拒绝时连接以 1013 关闭。
- 成功响应包含 `ok`、两个原始 ID 和首次判断时的 `state`。`active` 表示已受理停止，最终状态以轮次记录为准。已结束的轮次返回 `succeeded`、`stopped` 或 `failed`。重复请求沿用原结果，每次都校验权限。
- HTTP 缺少目标或控制号返回 400，找不到轮次返回 404。目标仍在排队或控制号已绑定另一轮时返回 409。停止不会删除或重排待发消息。单独撤回用 `DELETE /api/conversations/{id}/queue/{turnId}`。外部操作待核对时，仍需由会话所有者明确决定继续或丢弃冻结队列。
