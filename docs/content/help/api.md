---
title: 用 API 触发工作流
navTitle: 工作流 API
description: 为已发布的工作流创建 API Key，从外部系统启动运行、查询状态、下载产物和取消运行。
section: use
order: 25
keywords: [API, /v1, API Key, Bearer, CI, 外部触发, run_id, waiting_human, 产物下载, 取消]
---

![动画：在「访问 API」创建 Key，用 curl 启动运行并拿到 run_id，轮询状态经过 queued、running、waiting_human 到 completed，期间在 Grasp 里批准门禁，最后列出并下载产物。](/assets/help/video/api-zh.mp4)

外部系统（CI、工单系统、内部平台等）可通过独立的 `/v1` 接口触发工作流。该接口与浏览器使用的 `/api` 分开鉴权，仅允许启动**已发布**的工作流版本。

## 创建 API Key {#keys}

1. 发布工作流后，在工作流编辑器中打开「访问 API」。
2. 点击「创建 Key」，填写可辨识用途的名称（例如 `ci-pipeline`）。
3. 复制完整 Key。明文仅展示这一次，此后列表仅显示前缀与末四位。

每个 Key 仅对当前工作流有效。同一工作流可创建多个命名 Key 并分别吊销。服务端只保存 Key 哈希；请将其妥善存放在外部系统的密钥管理服务中，不要写入前端代码或公开仓库。「访问 API」页同时会根据输入节点的配置列出该工作流接受的 `inputs` 字段。

## 接口 {#endpoints}

所有请求均需携带 `Authorization: Bearer <API_KEY>`。鉴权失败返回 `401`；工作流 ID 与 Key 不匹配，或访问不属于该工作流的资源时返回 `404`。

| 方法与路径 | 作用 |
| --- | --- |
| `POST /v1/workflows/{id}/runs` | 启动一次运行，返回 `run_id` 与初始 `status` |
| `GET /v1/runs/{id}` | 查询运行状态 |
| `GET /v1/runs/{id}/artifacts` | 列出本次运行产出的产物 |
| `GET /v1/artifacts/{id}/download` | 下载产物文件 |
| `POST /v1/runs/{id}/cancel` | 取消运行 |

启动请求体中的各字段均为可选：

| 字段 | 说明 |
| --- | --- |
| `inputs` | 输入变量，键名见「访问 API」页 |
| `trigger` | `api`（默认）或 `manual` |
| `tags` | 运行标签 |
| `env` | 本次运行注入沙箱的环境变量，格式为 `[{"key": "…", "value": "…", "secret": true}]`；查询时密钥值会被遮盖 |

```bash
export GRASP=https://grasp.example.com
curl -X POST "$GRASP/v1/workflows/wf_9f2/runs" \
  -H "Authorization: Bearer $GRASP_KEY" -H "Content-Type: application/json" \
  -d '{"inputs": {"requirement": "给设置页加上深色模式"}}'
# {"run_id":"run_42","status":"queued"}

curl -H "Authorization: Bearer $GRASP_KEY" "$GRASP/v1/runs/run_42"
# {"run_id":"run_42","status":"waiting_human","current_node":"sign-off", …}

curl -H "Authorization: Bearer $GRASP_KEY" "$GRASP/v1/runs/run_42/artifacts"
# [{"artifact_id":"a_17","name":"spec.md","kind":"…","size_bytes":12700}]

curl -OJ -H "Authorization: Bearer $GRASP_KEY" "$GRASP/v1/artifacts/a_17/download"
```

## 运行状态 {#status}

| 状态 | 含义 |
| --- | --- |
| `queued` | 排队等待启动（例如等待沙箱容量） |
| `running` | 正在执行，`current_node` 为当前节点 |
| `waiting_human` | 停在人工门禁或澄清节点，等待相关人员在 Grasp 中处理 |
| `completed` | 已完成 |
| `failed` | 执行失败，`error` 字段说明原因 |
| `cancelled` | 已取消 |

外部系统通过轮询获取最新状态；遇到 `waiting_human` 时可继续等待，或通知负责人在 Grasp 的待办列表中处理。

## 当前限制 {#limits}

目前不支持 Webhook 回调、SSE 或 WebSocket 实时推送、从外部接口直接完成人工审批、OpenAPI 导出，以及跨工作流的平台级 Key。通过 API 触发的运行会在审计日志中记录为「用户 API Key」调用。
