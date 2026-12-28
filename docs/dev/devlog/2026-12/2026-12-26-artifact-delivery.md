# 2026-12-26（Artifact 在预览启动前即可交付会话文件）

- 日期：2026-12-26
- 范围：`plugins/artifact`、`plugins/agent-loop`、`plugins/mcp`、会话附件接口和产品装配测试。
- 做了什么：Artifact 注册时接入当前工作区、会话轮次和回复写入器，复用原有版本存储、交付回执和附件事务。生成的工具绑定直接传入存储与交付服务。删除 MCP Host 的产物字段和转发方法，预览启动只负责预览。权限查询后，MCP 按最新会话再次核对令牌，用同一次查询得到的作用域分发工具。
- 为什么：文件交付可以随会话就绪。请求仍按当前授权读取沙箱文件，同一轮次重复发送某个版本只追加一次，原轮次结束后不会投递到下一轮。
- 如何验证：运行 `go test ./cmd/grasp ./plugins/artifact/... ./plugins/agent-loop/... ./plugins/http/handlers ./plugins/mcp/...` 检查未启动预览时的写入、上传、重发、缺失文件、结束轮次及固定版本，并验证历史和文件工具能独立授权、查询授权期间令牌轮换会阻止文件访问。运行 `go run ./cmd/gen-plugins -check` 和 `python3 scripts/build-profile.py minimal --output "$(mktemp -d)/minimal" --verify`，在实际移除 Artifact 的构建中验证普通聊天图片附件。
