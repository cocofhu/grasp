---
title: 启动 Grasp
navTitle: 快速开始
description: 通过 Docker Compose 安装 Grasp 并创建首位管理员。
section: start
order: 10
keywords: [安装, 自托管, start.sh, Docker, 登录, doctor]
---

![动画：准备 Linux 主机，克隆仓库，执行 ./start.sh -d 启动网关和 Grasp，再用 ./start.sh setup-code 签发的安装码在 8080 创建首位管理员。](/assets/help/video/quickstart-zh.mp4)

## 准备主机 {#prerequisites}

需要一台已安装 Git、Docker 和 Docker Compose 的 Linux 主机。默认启动脚本会拉取发布镜像，并在本机拉起 Grasp 服务与 Docker 沙箱网关。如果计划在共享主机、生产环境、Kubernetes 或 E2B 上部署，请先阅读[部署配置](/help/configuration/)。

> 首次启动请使用空的 PostgreSQL 数据目录和专用沙箱资源。Compose 自动初始化两个数据库。参见[备份与恢复](/help/storage/#backup)。

## 启动发布镜像 {#start}

Server 在 8080 提供网页和 API。Gateway 在 18443 接收本池 Runner 的出站 WSS 登记，在 8091 提供短授权启动包下载。只对所需网络放行这些端口。

```bash
git clone https://github.com/cocofhu/grasp.git
cd grasp
./start.sh -d
```

PostgreSQL 监听 `127.0.0.1:15432`。如需更换端口，在 `.env` 中设置 `GRASP_LOCAL_POSTGRES_PORT`。开发模式的数据放在 `.devdata/`。

在宿主机浏览器打开 [http://localhost:8080](http://localhost:8080)，执行 `./start.sh setup-code` 签发一次性安装码，并在页面中创建首位管理员账号（源码开发模式使用 `./start.sh dev setup-code`）。

启动后，在宿主机验证两项服务的健康状态：

```bash
curl -fsS http://localhost:8080/api/health
docker compose --env-file .env --env-file .localdata/postgres.env -f compose.release.yaml exec -T gateway curl -q -fsS --noproxy '*' http://127.0.0.1:8090/readyz
```

首次创建沙箱时，网关会按需拉取沙箱镜像；如需提前拉取以缩短首次启动耗时，可执行 `./start.sh pull`。服务就绪后，继续阅读[首次运行](/guide/first-run/)完成模型与 Agent 配置。

## 日常命令 {#commands}

| 命令 | 作用 |
| --- | --- |
| `./start.sh logs` | 实时查看服务日志。 |
| `./start.sh restart` | 重建发布版服务并保留 `.localdata`。 |
| `./start.sh down` | 停止发布版服务并保留 `.localdata`。 |
| `./start.sh pull` | 更新发布镜像并预拉取默认沙箱镜像。 |
| `./start.sh dev -d` | 启动本地源码开发模式，前端支持热更新。 |

## 备份应用数据与附件 {#backup}

发布版 Compose 使用以下持久化目录与密钥，备份或迁移时请纳入同一套备份集，以确保恢复后的附件引用、沙箱记录与加密凭据保持一致：

| 位置 | 保存的内容 |
| --- | --- |
| `.localdata/postgres/` | PostgreSQL 16 的两个库 `grasp` 与 `grasp_gateway`。 |
| `.localdata/object-store`、`.localdata/secrets` | 本地 MinIO 数据与部署密钥。外接 S3 时备份整个安装前缀。
| `.localdata/postgres.env` | PostgreSQL 密码文件，单独保管并备份。 |
| 部署配置与原 `GRASP_SECRETS_KEY` | 恢复服务配置并解密数据库中已保存的凭据。 |

沙箱内的工作区文件由独立的[保存与恢复策略](/help/sandbox-lifecycle/)管理。备份应用数据前建议暂停写入或使用一致性快照；如果恢复后附件或图片出现 `blob:` 报错或 404，请先核对数据库与附件目录是否来自同一次备份。如需切换至 MySQL、PostgreSQL 或 S3 对象存储，见[存储与备份](/help/storage/)。
