# 2026-12-12（Codex 模型组支持 GPT-6.3 Astra）

- 日期：2026-12-12
- 范围：`codingtools/codex.yaml`、`server/internal/clicatalog`、`server/internal/modelrouting`、`server/internal/handlers/testdata`、`web/src/data`、`web/e2e/model-routing.spec.ts`、`CHANGELOG.md`
- 做了什么：加入 `gpt-6.3-astra`，标记推荐，显示 272K 上下文，默认推理档位为 `low`。模型组可选常规档位和 Fast，使用 OpenAI 官方 Responses API 的 Codex 连接也可为此模型启用 Fast。Persistent 依赖独立的长任务执行机制。
- 为什么：Grasp 的 Codex 选择器使用随版本发布的模型清单，需要收录上游已开放的模型。上游目录列出的最低客户端版本为 0.177.0。 [Codex 上游目录](https://github.com/openai/codex/pull/67276) · [OpenAI 模型文档](https://developers.openai.com/api/docs/models/gpt-6.3-astra)
- 如何验证：生成目录、模型路由、HTTP 契约、Chromium 模型组保存及重开回归和 Web 构建均通过。使用 Codex CLI 0.177.1 和本地模拟 Responses 端点验证 Standard、Fast、推理档位切换和重启后的恢复。
