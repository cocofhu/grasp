# 2026-12-01（沙箱镜像瘦身：语言工具链改为可选，清理安装缓存）

- 日期：2026-12-01
- 范围：`sandbox-gateway/sandbox/Dockerfile`、`sandbox-gateway/sandbox/scripts/install-agent.sh`、`.github/workflows/ci-sandbox.yml`、`CHANGELOG.md`
- 做了什么：
  - 新增构建参数 `EXTRA_TOOLCHAINS`（逗号列表，可选 `go`、`java`，默认空）。Go + gopls、OpenJDK 11 + Maven + Gradle 只在列出时安装；未知项让构建失败。默认镜像保留 Node、Python、C/C++。
  - 去掉 `valgrind`（连带 `libc6-dbg`、`libc6-i386`）。
  - 去掉 `ENV JAVA_HOME`，改为 profile 里目录存在时才导出，避免指向不存在的 JDK。GOPATH / GOPROXY / PATH 保留，Agent 后装 Go 可直接用。
  - 安装缓存在产生它的同一层删除：`install-agent.sh` 退出时删 `/root/.npm`；yarn/pnpm 层和 chrome-devtools-mcp 层删 `/root/.npm`；code-server 层删 `/root/.cache/code-server`（残留 .deb）；gopls 编译后 `go clean -cache -modcache`。
  - CI 的完整镜像构建传 `EXTRA_TOOLCHAINS=go,java`，覆盖可选层；发布流程保持默认（不装）。
- 为什么：`ghcr.io/cocofhu/universal-sandbox:latest` 解压后约 9.2 GB。实测其中 npm 缓存 918 MB、code-server 安装包缓存 259 MB、Go 构建与模块缓存 524 MB 都是纯浪费；Go 全套约 827 MB，Java 系 + valgrind 等约 600 MB，而运行时包和 Agent 都不依赖它们，Agent 有 root 可按需安装。
- 如何验证：
  - 本地以 `BASE_IMAGE=ubuntu:22.04 USE_CN_MIRROR=false` 构建对照（大小为各层解压后之和 / 压缩后内容大小）：同为 `opencode,codex` 时改动前 6.68 GB / 2.87 GB，改动后 4.35 GB / 1.64 GB，加 `EXTRA_TOOLCHAINS=go,java` 为 5.08 GB / 1.98 GB；默认八个 Agent 的新镜像 6.33 GB / 2.21 GB，发布中的 `latest` 为 8.98 GB / 3.66 GB。
  - 新镜像跑通 `test-runtime-e2e.sh`；八个 Agent 逐个跑 `test-agent-connect.sh`。claude_code（Anthropic Messages）、codebuddy 与 opencode（Chat Completions）通过 `GRASP_MODEL_CONNECTION` 接 DeepSeek，deepseek_harness 用原生密钥，四者都完成真实对话；codex、cursor、trae、kimi_code 无对应凭据，只验证到启动、版本与握手。claude_code 需要平台下发的 `/root/.claude/mcp.json`，本地测试时手动放入空配置。
  - `go,java` 镜像里 Go 1.26.11、gopls v0.23.0、OpenJDK 11、Maven 3.6.3 可用，`JAVA_HOME` 正确；默认镜像无 Go / Java，`JAVA_HOME` 为空，npm / code-server / Go 缓存均不存在。
  - `shellcheck-error.sh`、`actionlint.sh` 通过。
