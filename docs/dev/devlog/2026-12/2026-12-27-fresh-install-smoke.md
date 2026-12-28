# 2026-12-27 全新安装验证本池启动包和首次请求

- 日期为 2026-12-27，关联 #1850。
- 范围覆盖 `scripts/*probe*.py`、`scripts/build-profile.py`、`scripts/real-backend-smoke.py`、`scripts/check-postgres-ha.py`、`sandbox-gateway/scripts/`、沙箱 Dockerfile、`start.sh`、CI 及 HTTP 和 Sandbox 的 Doctor 入口。
- 原有安装检查只创建了项目记录，缺包时也会通过。Doctor 直接请求创建沙箱，没有可供启动包发布者核对的项目预留。现在诊断走项目准入、整批输入发布、桥接认证和受限清理，保留原有归属校验。
- 私有构建中的 Server、Gateway 和运行包与沙箱引导镜像按版本和摘要关联。启动检查复用正式镜像的引导层，使用空卷，等待 Gateway 就绪并核对能力后再启动 Server。记录器只把请求转给本池 Gateway，核对清单、Git 输入和运行包的响应摘要。无 Web 的产品还会以首个账户创建真实会话。
- 在 Linux 上用 PostgreSQL 16、Moto 5.2.7 和本次构建的等级 5 镜像执行 `python3 scripts/test-startup-probe.py` 及 `python3 scripts/build-profile.py minimal --output "$(mktemp -d)/minimal" --verify --smoke`。首个会话进入 running，诊断沙箱登录成功。单独移走测试配置中的运行包路径后，安装接口可用，诊断创建返回 502，Gateway 未接受创建请求。仅旧地址的进程启动失败。
- 本项没有发布镜像，也没有验证外部云池、真实模型或全量工具链镜像。
