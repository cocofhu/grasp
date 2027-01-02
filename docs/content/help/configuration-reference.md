---
title: 配置项索引
description: 按配置名查找 Grasp 环境变量、YAML 键、默认值与用途。
section: deploy
order: 20
reference: server
keywords: [环境变量, YAML, GRASP, SBGW, 默认值, 配置项, precedence, 端口]
---

[部署配置](/help/configuration/)说明如何修改和验证配置。[常规设置](/help/settings/)解释页面中的运行参数和可编辑的业务设置。

## 沙箱网关、模板与运行时参数 {#gateway}

可按后端查阅[网关参数](/help/gateway-reference/)，或在仓库的[完整部署参数参考](https://github.com/cocofhu/grasp/blob/main/CONFIGURATION.md)中查看 Docker、Kubernetes、E2B 网关与沙箱运行时字段；传输模式与预览策略选择见[网关与预览](/help/gateway/)。

## Grasp 服务端字段 {#platform}

下表直接来源于服务端生成的配置参考，涵盖环境变量、YAML 路径、数据类型、默认值、敏感性标记与说明。Compose 编排文件与网关默认值均可能影响最终生效值，具体判定规则见[覆盖顺序](/help/configuration/#precedence)。
