---
title: 常见问题与排查
navTitle: 常见问题
description: 按失败阶段排查凭据、仓库克隆、沙箱容量、应用预览与配置未生效等问题。
section: support
order: 10
keywords: [401, 403, 404, clone failed, timeout, capacity, OOM, failed, 找不到模型, 回收, 排错]
---

## 先定位失败阶段 {#diagnose}

遇到 Solo 故障时，先从「沙箱信息 → 基本信息 → 导出 Trace 日志」下载诊断包。结合 `summary.txt` 和 `manifest.json` 确认最后进展与日志缺口。排查工作流时，可从运行详情或待办列表记录首次失败的阶段、报错、Agent、模型组和沙箱状态，再按下表定位。

| 现象 | 优先检查 | 下一步 |
| --- | --- | --- |
| 模型组不可用、模型列表为空或 API 返回 401 | 凭据有效性、API 地址与协议、Agent 绑定关系 | 在凭据页刷新账号或重选可用模型组，用一条短指令验证。[模型组与智能体](/help/agents-models/) |
| 仓库克隆返回 401、403 或提示分支不存在 | 仓库 URL、Host、协议与账号权限 | 核对已保存的凭据并用有权限的分支重试。[仓库与 Git 授权](/help/repositories/) |
| 沙箱长时间停留在准备中 | 首次镜像拉取、模板配置、启动日志与网关 `/healthz` | 查阅网关日志中首个报错步骤，核对就绪超时与模板规格。[网关与预览](/help/gateway/) |
| 提示容量不足或运行持续排队 | 当前沙箱占用与上限、是否存在待释放沙箱 | 停止闲置会话或调高容量上限；Docker / Kubernetes 沙箱会持续占额直至显式释放。[常规设置](/help/settings/#sandbox-capacity) |
| 应用预览不可用 | 应用是否正常监听、是否已调用 `set_preview`、预览暴露策略 | 先在沙箱终端验证监听端口，再核对网关预览暴露规则。[网关与预览](/help/gateway/#preview) |
| 保存设置后实际行为未变 | 字段配置来源、环境变量锁定状态、属于运行时生效还是重启生效 | 对照覆盖顺序与生效时机，必要时新建沙箱验证。[部署配置](/help/configuration/#precedence) |
| 恢复备份后附件无法显示 | 数据库与附件目录的备份时间点是否一致 | 从同一次完整备份恢复，并核对自定义 `storage.blobs_root` 路径。[存储与备份](/help/storage/#backup) |

## Agent 回合卡住或提前结束 {#timeouts}

先在运行详情中区分触发的是等待沙箱就绪、Agent 无动作超时、画布节点总时限，还是停在人工门禁。执行构建或长命令期间，CPU 与磁盘 I/O 活动会纳入无动作检测。若回合已终止，请先保存所需日志与产物，再在可用环境中复现最小步骤。四类时限说明见[部署配置](/help/configuration/#time-limits)。

## 排查空闲回收与恢复状态 {#restore}

E2B 后端会自动回收空闲沙箱并在下次使用时按快照恢复。请先在沙箱信息面板核对当前状态（已停止、保存中或恢复中）；如需保活开发服务器，请确认「保持运行」开关或本地 IDE SSH 连接状态。Docker 与 Kubernetes 不参与自动空闲回收，完整对比见[沙箱生命周期](/help/sandbox-lifecycle/)。

提交问题反馈时，请附上 Grasp 与沙箱网关版本、后端类型、复现步骤及最早出现的报错信息：[提交问题](https://github.com/cocofhu/grasp/issues/new)。
