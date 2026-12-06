# 2026-12-07（镜像扫描与依赖审查）

- 日期：2026-12-07
- 范围：`.github/workflows/ci.yml`、`.github/workflows/ci-sandbox.yml`、`.github/workflows/security.yml`、`.github/scripts/trivy-image.sh`、`.github/trivy-*-ignore.yaml`
- 做了什么：在服务端和沙箱构建任务中扫描本地镜像并保留 JSON 报告。Trivy 阻止有修复版本的严重漏洞。PR 依赖审查阻止新增的高危及以上漏洞，并把新增依赖的许可证写到任务摘要。
- 为什么：用实际构建产物验证镜像供应链，并在引入依赖时检查已知漏洞。
- 如何验证：离线测试覆盖工具下载重试、缓存、校验和错误及镜像报告判定。首次构建报告中服务端有 7 条、沙箱有 4 条可修复的 CRITICAL 命中。按报告的漏洞、包版本和路径登记至 2027-01-07，并用 Trivy 对两份报告复验。
