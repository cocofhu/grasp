# 2026-12-26 SSH 监听与配置迁入可选插件

- 日期：2026-12-26
- 范围：`plugins/ssh-gateway/`、`plugins/sandbox/api/sshaccess/`、`plugins/{identity,http}/`、`cmd/grasp/`、`profiles/` 和对应生成清单、检查与文档。
- 做了什么：`ssh-gateway` 读取并校验 `plugins.ssh-gateway`，沿用环境变量，项目恢复后才监听。通过公开的会话接口复用 Sandbox 租约与转发，由 Identity 继续管理公钥。HTTP 读取已启动的端点。停止时撤销回调，关闭待握手和已认证连接，取消租约申请，等待转发和复核任务退出。
- 为什么：主程序不再持有 SSH 的专用启动和停止分支。裁剪插件后不应链接监听器或配置，也不应影响公钥管理。启动失败和停止后都应允许重新绑定端口。
- 如何验证：`go test -race -count=1 ./plugins/ssh-gateway/...` 覆盖禁用、端口冲突、回滚、连接清理、同端口重启和 OpenSSH。用 `go test ./cmd/grasp ./plugins/sandbox/manager/resident -run 'TestSSH|TestCompiledSSH' -count=1` 检查装配、撤销与租约释放。隔离网络内用 Thonny 5.0.1 的远程 Python 通过网关连接临时 OpenSSH，确认远端写入和回显 1839，停止后租约清零。以上通过。`python3 scripts/build-profile.py minimal --verify --output "$(mktemp -d)/minimal"` 通过，裁剪后的依赖与二进制均无监听器。
