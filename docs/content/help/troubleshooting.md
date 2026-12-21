---
title: 常见问题与排查
navTitle: 常见问题
description: 按失败阶段排查凭据、仓库克隆、沙箱容量、应用预览与配置未生效等问题。
section: support
order: 10
keywords: [401, 403, 404, clone failed, timeout, capacity, OOM, failed, 找不到模型, 回收, 排错]
---

## 先定位失败阶段 {#diagnose}

先打开会话的沙箱信息面板，记录首次失败的阶段、报错原文、所用 Agent 与模型组、Runner 后端类型，以及当前沙箱属于新建还是恢复。收集日志时请保留完整上下文并脱敏密钥与凭据，随后按首个失败阶段对照下表排查：

| 现象 | 优先检查 | 下一步 |
| --- | --- | --- |
| 模型组不可用、模型列表为空或 API 返回 401 | 凭据有效性、API 地址与协议、Agent 绑定关系 | 在凭据页刷新账号或重选可用模型组，用一条短指令验证。[模型组与智能体](/help/agents-models/) |
| 仓库克隆返回 401、403 或提示分支不存在 | 仓库 URL、Host、协议与账号权限 | 核对已保存的凭据并用有权限的分支重试。[仓库与 Git 授权](/help/repositories/) |
| 沙箱长时间停留在准备中 | 首次拉取镜像、模板、启动日志和 Runner 连接 | 在对应 Runner 容器内执行 `sandbox-gateway -healthcheck`。核对资源池 ID、Server 地址及日志中第一条错误，再检查项目 Runtime 能否连接 Server。 |
| 沙箱容量不足 | 当前沙箱占用与上限、是否有沙箱正在释放 | 确认项目中的所有会话都空闲后再停止沙箱，或调高上限。[常规设置](/help/settings/#sandbox-capacity) |
| 应用预览不可用 | 应用是否正常监听、是否已调用 `set_preview`、预览暴露策略 | 先在沙箱终端验证监听端口，再核对预览域名与 Runtime 连接。[Runner 与预览](/help/gateway/#preview) |
| 保存设置后实际行为未变 | 字段配置来源、环境变量锁定状态、属于运行时生效还是重启生效 | 对照覆盖顺序与生效时机，必要时新建沙箱验证。[部署配置](/help/configuration/#precedence) |
| 恢复备份后附件无法显示 | 数据库与附件目录的备份时间点是否一致 | 从同一次完整备份恢复，并核对自定义 `storage.blobs_root` 路径。[存储与备份](/help/storage/#backup) |

## Agent 回合卡住或提前结束 {#timeouts}

如果助手提出了问题，先在会话里回复。若无需回复，请检查沙箱是否就绪、当前回合与排队状态。构建和长命令可能暂时没有输出，先检查 CPU 与磁盘活动。

交接任务在独立会话中运行。点击交接通知中的「查看对话」即可检查接收方队列和输出。通知已消失时，在原会话的「沙箱信息」中选择接收方会话。如果没有目标会话，先确认助手获准调用 [`agent_handoff`](/help/grasp-tool/#handoff)。新建工作区还需要 `workspace_create`。若返回 `ready: false`，请先[修复或排除失败的仓库](/guide/workspaces/#retry)，再用相同参数重试交接。

## 排查空闲回收与恢复状态 {#restore}

E2B 后端会自动回收空闲沙箱并在下次使用时按快照恢复。请先在沙箱信息面板核对当前状态（已停止、保存中或恢复中）；如需保活开发服务器，请确认「保持运行」开关或本地 IDE SSH 连接状态。Docker 与 Kubernetes 不参与自动空闲回收，完整对比见[沙箱生命周期](/help/sandbox-lifecycle/)。

提交问题反馈时，请附上 Grasp 与 Runner 版本、后端类型、复现步骤及最早出现的报错信息：[提交问题](https://github.com/cocofhu/grasp/issues/new)。
