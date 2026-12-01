# 2026-11-30（E2B 网关接入腾讯云 Agent Sandbox）

- 日期：2026-11-30
- 范围：`sandbox-gateway/gateway/internal/driver/e2b/`（`client.go`、`envd.go`）、`sandbox-gateway/gateway/internal/config/`、`sandbox-gateway/gateway/cmd/server/`、`sandbox-gateway/deploy/e2b/`（`ags.Dockerfile`、`prepare-ags-template.py`、`prepare-template.py`、`requirements-ags.txt`、README、示例配置）、`compose.e2b.yaml`、`CONFIGURATION.md`、帮助中心（新增 `docs/content/{,en/}help/deploy-ags.md`，更新 `{deploy-e2b,deploy-cloud,gateway}.md`）与首页（`docs/scripts/home.mjs`），动画（`docs/motion/src/scenes/Deploy.tsx` 新增 `ags` 驱动，渲染 `docs/site/assets/help/video/deploy-ags-{zh,en}.{mp4,webp}`）
- 做了什么：
  - E2B 配置新增 `dialect`（`SBGW_E2B_DIALECT`），目前只接受空值或 `tencent-ags`，未知值在配置校验和驱动构造时都会被拒绝。`tencent-ags` 下只跳过 provider 上报的 envdVersion 门槛；沙箱 ID、envd/traffic 令牌和所有权校验不变。
  - `StartDetached` 显式传 `cwd: "/"`，这是 envd 进程接口的标准字段，对所有 provider 生效。
  - `prepare-template.py` 的 `validation_command` 增加可选的 `envd_minimum`，用于实测镜像内 envd 版本以及 `/bin/sh`、`/bin/bash`、`/usr/bin/nice`。E2B 原有路径不传该参数，行为不变。
  - 新增 `prepare-ags-template.py`：预热镜像并核对固定摘要，创建声明 `49983`/`8081`、`Scheme: HTTP` 健康检查和 Storage 档位的 Tool，用 E2B SDK 起探针 guest（`cwd: /`），输出 `gatewayE2B` 与 `gatewayTemplates`。新增 `ags.Dockerfile`，在固定摘要的环境镜像上叠加腾讯修改版 envd v0.5.14，并写入与 E2B 模板相同的 profile.d 环境文件。
- 为什么：讨论 #1380。实测发现 AGS 有三处行为与标准 E2B 不同：
  1. E2B API 固定上报 envdVersion `0.2.10`，与镜像内实际运行的 envd（0.5.14）无关，原门槛会拒绝所有 AGS 沙箱；
  2. 创建请求带 envVars 时，AGS 通过 `/init` 把默认工作目录设为 `/workspace`，Grasp 镜像没有该目录，引导第一步失败；
    3. Storage 只有 1/5/10/20Gi 四档，20Gi 可用 19.6 GiB。因此 AGS 工具把桌面模板的最低工作区从 30 GiB 降到 10 GiB（`validate()` 新增 `desktop_min_workspace_gib` 参数，E2B 默认值不变），CPU/内存门槛不变。
  另外，拉取 CCR 个人版镜像的角色也必须挂 `QcloudTCRReadOnlyAccess`，只挂 CCR 策略会报 `AuthFailure.Registry`。
- 如何验证：
  - 离线：gateway `golangci-lint`、`go vet`、`cover-check.sh gateway 90`；`python3 -m unittest discover -s sandbox-gateway/deploy/e2b -p 'test_*.py'`（32 项）。
  - 真机（广州，`universal-sandbox:4.0.4` + `ags.Dockerfile`，4C/8G/20Gi）：`prepare-ags-template.py` 冷预热约 4 分钟，探针测得 envd 0.5.14、工作区 21,052,461,056 字节。用其输出的 Tool 跑本仓库 E2B 驱动的完整生命周期（临时 `agslive` 测试，未提交）：Create 加 bootstrap 13 秒就绪，SSH/8765/8744 可用，CDP 约 20 秒内可用，动态发布 5173 预览返回 200，原生暂停 10.6 秒，恢复加就绪 3.4 秒后各服务与预览正常，销毁后 provider 返回 404。测试资源已全部删除。
  - 桌面真机（`universal-sandbox:4.0.4-desktop` + `ags.Dockerfile`，4C/8G/20Gi，`--desktop --minimum-workspace-gib 10`）：冷预热约 6 分钟，缓存 15.9 GB。驱动 Create 加 bootstrap 10 秒就绪；`/api/capabilities` 显示 `desktop.available`，`/api/desktop/status` 为 `shellReady`；noVNC 握手返回 `RFB 003.008`。按产品 MCP 预设通过 stdio 驱动：桌面 MCP 能列应用、截图（1920x1080）、`launch_app blender`，3 秒内出现窗口；Blender 插件 6 秒内监听 6092，`blender-mcp` 的 `execute_blender_code` 新建立方体并读回。暂停 9.6 秒，恢复加就绪 4.1 秒，之后 Blender 窗口和场景对象仍在，截图与暂停前一致。
  - 评审跟进（真机，CCR 个人版）：纯 `repo@sha256:` 引用会被拒绝（`Digest-only image references are not supported for personal CCR registries`）；`repo:tag@sha256:` 可用，tag 指向别的摘要时预热和建工具都报 `does not resolve to the supplied digest`。用 tag 创建的工具会固定摘要：把同一 tag 覆盖推送成另一镜像后，新沙箱仍运行原镜像。据此准备工具改为传完整的 tag+digest 引用；`ags.Dockerfile` 的 envd 镜像按摘要固定；`--minimum-workspace-gib` 默认取档位减 1，桌面模式档位不足时明确报错；支持 `TENCENTCLOUD_SESSION_TOKEN`。
  - 尚未在 AGS 验收：Grasp Server 回连链路（真机测试用 `file://` 运行时包代替）、沙箱内 Docker、`keep > 1` 独立快照、VPC 网络。
