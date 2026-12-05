# 2026-12-05（真实模型中英双语回归）

- 日期为 2026-12-05。
- 范围：新增 `sandbox-gateway/scripts/test-bilingual-real-model.py`。本条记录回归方式和结果，对应 #1445 的第 10 个 PR。
- 方式：按 `ci-agent-e2e.yml` 用本分支构建服务端、沙箱网关、运行时包和沙箱镜像（`AGENT_PROVIDERS=deepseek_harness`）。脚本启动真实的 Grasp、网关和 Docker 沙箱，并在本机用 `git http-backend` 提供一个演示仓库。Onboarding 的语言分别为 `zh-CN` 和 `en`，模型为 DeepSeek Harness 平台凭据的 `deepseek-flash`。随后运行一次 Solo 会话（要求先调用 `get_history`，再介绍自己），再完整运行默认工作流：澄清（用户发开场需求，Agent 写好产物后「确认并流转」）、实现、测试评审、交付。需求是新增 `hello.py` 和 unittest 测试。报告统计每条回复、节点输出和产物里中文字符的占比。密钥只从环境变量读取。
- 结果：两种语言的完整流程都跑通，各节点按设计调用 MCP 工具（澄清写 `clarified_requirement`、`plan`，实现更新计划状态，测试评审写 `test_result`、`review`，交付写 `merge_request`，各节点调用 `node_complete`），Agent 把提交推到了演示仓库。
  - 英文：Solo 回复、澄清对话、6 个产物、所有节点输出和提交信息里的中文占比都是 0。在英文沙箱里检查编码工具的会话记录，平台加给模型的提示词框架、`AGENTS.md`、规则和工具结果都是英文。
  - 中文：回复、产物和提交信息都是中文，计划里照常使用「不涉及」，行为与改动前一致。
- 回归中发现并已修复的问题：
  - 沙箱运行时仍有中文：英文澄清失败原因里出现「与 Agent 的通信已结束（stdout 已关闭）」，每轮提示词的框架也是中文。见 `2026-12-05-sandbox-runtime-language.md`。
  - 英文 Onboarding 的默认工作流节点提示词仍是中文。见 `2026-12-05-web-copy-and-role-pack-source.md`。
- 测试注意：同一台机器上并行运行两种语言时，两个网关会争用沙箱预览端口，所以要依次运行。Solo 会话标题会进入 `get_history` 的摘要；用含 bilingual 的标题时，模型会把它当成双语回复的要求，因此脚本使用中性的标题。
- 英文文案仍需熟悉 Agent 行为的人审阅后再合并。
