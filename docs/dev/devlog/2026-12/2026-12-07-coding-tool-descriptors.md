# 2026-12-07 编码工具描述与生成

- 日期：2026-12-07
- 范围：`codingtools/`、`server/cmd/gen-codingtools`、服务端编码工具数据、Web 认证与模型选择、沙箱 provider 数据、模块指南和 CI 的生成校验。
- 做了什么：声明现有八种产品工具。分别生成 API 能力与站点、凭据和运行时环境映射、模型目录、Web 清单和沙箱 provider 常量。保留手写 Backend 枚举和现有进程适配器。
- 为什么：将各消费方共享的产品数据放到每种工具各自的描述，按原有投影保留各自的字段、顺序与作用域。OpenCode 继续公开 `exec-json`，沙箱实际运行 `opencode serve`，Web 的命令提示仍为 `opencode`。
- 如何验证：先用生成数据与原手写能力、站点模型和沙箱默认模型深比较，再切换调用方。新增表征覆盖环境变量与排序、密钥类型、能力与全部静态模型和 Web 展示。运行 `go run ./cmd/gen-codingtools -check`，检查描述与类型、安装预设、镜像等级、Agent E2E 矩阵以及生成内容。
