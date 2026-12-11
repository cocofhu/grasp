# 2026-12-11（升级 Go 安全补丁）

- 日期：2026-12-11
- 范围：Go CI 和沙箱镜像工具链、服务端及沙箱相关的 Go 依赖、`govulncheck` 本地命令和贡献文档。
- 做了什么：将 Go 的固定补丁版本升级到 1.26.12。将三个模块的 `golang.org/x/net` 升为 v0.64.0，同步其传递依赖和引用插件的依赖图。官方 `golang:1.26-bookworm` 构建镜像也提供 1.26.12。
- 为什么：Go 1.26.11 会报告 GO-2026-7051、GO-2026-7037、GO-2026-7052 等标准库漏洞。升级工具链后，扫描仍报告使用 `golang.org/x/net` 的 GO-2026-7051 和 GO-2026-7052。
- 如何验证：在原 `main` 上复现漏洞报告。用 Go 1.26.12 和更新的依赖运行 `./.github/scripts/govulncheck-check.sh`，server、gateway 和 sandbox 三个模块的调用漏洞计数均为 0。

`TestSSHKeyValidation` 使用带有测试用户 principal 的证书夹具，因为升级后的 `x/crypto/ssh` 签名要求至少一个 principal。用例继续验证 Grasp 拒绝上传证书。
