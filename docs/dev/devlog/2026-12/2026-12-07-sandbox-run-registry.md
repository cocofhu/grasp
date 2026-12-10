# 2026-12-07（工作流沙箱注册边界）

- 日期：2026-12-07
- 范围：`internal/sandbox/api`、`internal/sandboxops`、`runtime`、`services`、组合根和模块清单。
- 做了什么：将 Solo Steer 的队列状态转换归到调用方。工作流通过 SandboxOps 注册原服务的沙箱能力，统一容量错误值。保留原 Sandbox 记录、状态对象和锁。
- 为什么：#1472 将队列、提供者接线和持久记录分给它们各自的所有者。
- 如何验证：核对容量占位、运行接管、可选 Runtime 能力和切换时的 Steer 响应。跑全量 Go、竞态、HTTP 表征和三库模式检查。
