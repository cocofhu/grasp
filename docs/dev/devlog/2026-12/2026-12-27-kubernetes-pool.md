# 2026-12-27 全新 Kubernetes 池的双副本验收

- 日期为 2026-12-27，关联 #1880。
- 范围覆盖 `sandbox-gateway/deploy/k8s`、Gateway 配置回归、`plugins/sandbox/gateway` 的 live 夹具、`scripts/k8s*` 和部署指南。
- 通过 StatefulSet 和各自的 HTTPS 地址为两个 Gateway 分配稳定身份。Runner 通过集群内 WSS 登记，副本共享 PostgreSQL、Redis 和状态密钥。安装示例保留最小作用域 RBAC 与禁用孤儿回收的默认值。
- 既有恢复夹具没有按项目和分配取得当前凭据，且还原后未交还写权。现在用独立 PG schema 与私有对象存储验证新凭据、活动、归档、恢复确认和实际读写。快照恢复继续保留原凭据。
- 按部署指南执行 `python3 -B scripts/test-k8s-probe.py`、Gateway 配置及 Manager 回归。一次性 K3s 入口 `scripts/k8s-smoke.py` 核对 504 后迟到、接管、滚动、归档释放及最终库存，详细实测和环境边界在 PR 记录。
