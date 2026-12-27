# 2026-12-27 SSH 按租约所属的池、实例和启动身份开流

- 日期：2026-12-27
- 范围：`plugins/sandbox/gateway`、`plugins/sandbox/manager/resident`、`plugins/ssh-gateway`、`kernel/lifecycle`、`cmd/grasp`、命令执行测试、`sandbox-gateway` 联调脚本和文档。
- 做了什么：删除 Server 的沙箱 SSH 回环监听和地址拨号。外部租约、终端、文件操作与归档恢复按需打开独立的 `link.SSH` 流。池传输接收显式绑定，SSH 握手只负责在已打开的流上认证。主机密钥按池内实例和启动身份固定，替换实例或关闭池时取消未完成的请求并释放活动流。编译产物测试将已占用的临时监听器交给 SSH 插件。
- 为什么：原入口会为每个沙箱常驻一个本地端口。连接随 Runner 跨副本切换后，需要重新按同一工作区的有效身份开流。测试先释放端口再启动插件也可能被其他用例抢占。
- 如何验证：用隔离 PostgreSQL、Redis、测试 S3 和假工作区运行 `sandbox-gateway/scripts/test-runner-registration.sh`。同一个 Runner 从 A 切到 B，两次均由对端转发。SSH 重连读回原标记，删除公钥后对应流和租约消失，邻接流仍可读。竞态测试覆盖认证、续租、终端和恢复。三次替换均保留四个服务地址和一个预览监听。编译产物端到端用例连续八轮通过。未使用外部资源池或真实用户数据。
