# 2026-12-01（set_preview 改为检查服务是否脱离 Agent 终端，不再杀进程重拉）

- 日期：2026-12-01
- 范围：`server/internal/services/preview_listener.go`（原 `preview_keepalive.go`）、`server/internal/mcp/preview.go`、`server/internal/mcp/tools.go`、`server/internal/models/prompts.go`、`sandbox-gateway/sandbox/scripts/preview-inject.sh` 及对应测试
- 做了什么：删除 `KeepalivePort`（按端口找进程、杀掉、用 `setsid` 重拉），换成只读的 `DetachedListener`。它找到端口上的应用进程，跳过转发到 `localhost:<port>` 的 socat，优先本机可达的地址；再沿父进程链判断：PID 1 以下的祖先只要有一个和监听进程不在同一会话，就算还挂在 Agent 终端里。这时 `set_preview` 失败，并返回 `kill <pid>; (cd <目录> && setsid nohup <原命令> … &)`，由 Agent 自己重启。`ListenAddrs` 的诊断同样跳过转发进程。`preview-inject.sh` 的 `port_listening` 只把 `127.0.0.1` 能连上的监听算数。提示词和工具描述改为"平台不会替你重启"，并给出 `(setsid nohup … &)` 写法。
- 为什么：#1386。E2B 的 envd 会为每个回环端口在 eth0 上起一个 socat，`ss` 常把它排在应用前面。旧逻辑选中 socat 重拉，真正的应用留在 Cursor 后台终端里，回合结束被一起关掉，预览 503。即使选对进程，杀掉重拉也会丢状态，命令行还原也不完整。
- 如何验证：在 E2B 沙箱（Cursor）里分别用四种方式起服务，用新脚本检查：后台终端前台运行、后台终端里 `setsid … & sleep` 判为挂在终端里；`(setsid nohup … &)`、普通命令里的 `nohup … &` 判为已脱离；四个端口上的 envd socat 都被跳过。回合结束后实测：后台终端前台运行的服务被关掉，两个判为已脱离的仍可访问；后台终端里 `setsid … &` 起的服务也活了下来，说明 Cursor 按会话或进程组结束终端，这种情况的判断偏严，Agent 照提示重启一次即可通过。`docker run -p` 发布的端口（监听者是 dockerd 下的 docker-proxy）判为已脱离。新增测试在真实 `ss` 和进程树上覆盖终端子进程、孤儿会话、socat 排在前面三种情况。server 和 sandbox 的 Go 测试、vet、lint、覆盖率门槛通过。
