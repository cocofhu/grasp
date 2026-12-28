# 2026-12-28 跨节点接续保存设备授权结果

- 日期：2026-12-28
- 范围：plugins/agent/credentials、sandbox-gateway/scripts、deploy
- 做了什么：在租约内用加密授权结果替换一次性设备码，提交凭据后再清理 Redis。新凭据使用预留 ID，重新登录按原密钥版本更新。页面在验证码过期后两分钟内可以查询过期状态。为两套 Agent 测试启动脚本注入独立的 Server Redis。
- 为什么：授权成功和存储提交之间可能出现 Redis 短暂不可用、数据库写入失败或副本退出。恢复时需要避免重复兑换和覆盖后续登录。
- 如何验证：使用模拟授权服务注入 Redis 写入和数据库故障、模拟 SQL 提交前后节点退出。使用真实 Redis 与 SQLite、PostgreSQL、MySQL 跑并发轮询及竞态检查，运行 HTTP 凭据用例和 Agent 脚本测试。
