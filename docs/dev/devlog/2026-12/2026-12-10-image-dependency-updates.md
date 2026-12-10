# 2026-12-10 更新镜像依赖

- **日期** 2026-12-10
- **范围** `server/Dockerfile`、`sandbox-gateway/sandbox/{Dockerfile,scripts/install-agent.sh,internal/agents/trae.go}`、`sandbox-gateway/scripts/agent-platform-wire-fixture*`、`.github/trivy-*-ignore.yaml`。
- **做了什么** 将服务端和沙箱 Node.js 更新到 24.24.0，更新 Debian 的 libgnutls30 和 perl-base，并将沙箱 code-server 固定在 4.150.0。Trae CLI 2 采用官方校验包 0.221.0，使用 `-c model=...` 启动 ACP，并在创建会话前发送实际 CLI 声明的 PAT 认证方法。旧沙箱继续使用原启动参数。移除首次扫描的全部例外。
- **为什么** 现有镜像扫描依赖限时例外。Trae 的旧版 Go 二进制内置 kin-openapi 0.133.0，更新后的 Trae CLI 2 提供不同的模型启动参数。
- **如何验证** 实际重建服务端和全 Agent 沙箱镜像，用项目固定的 Trivy 0.77.0 扫描，核对已安装组件版本。运行沙箱运行时包 E2E 与 Agent 接入测试，并完成 OpenCode 替身对话和 DeepSeek Harness 握手。Trae CLI 0.221.0 的真实进程返回 ACP v1 初始化结果。
