# 2026-12-22（按构建配置装配 HTTP 与交付物）

- 日期：2026-12-22
- 范围：plugins、internal/http/api、internal/router、cmd/gen-plugins、scripts/build-profile.py、CI。
- 做了什么：将 Web、产物、引用和工作区变更的路由挂载移到插件目录。入口先绑定身份和会话中间件，再由构建生成的代码调用已选插件的挂载函数。根据同一配置输出 OpenAPI、工具清单、文件摘要与 Go 实际依赖。四个构建在独立目录执行，编译前删除未选择的插件和来源。
- 为什么：移除插件后不应通过嵌入页、下载地址或遗留 API 继续访问。无界面服务不需要 Node 或静态文件，浏览器侧另测保留产物但去掉引用和变更视图的组合。
- 如何验证：运行 go test ./cmd/gen-plugins ./internal/router ./internal/handlers ./internal/archguard 和 .github/scripts/actionlint.sh。完整与最小配置均核对 30 个可选入口的实际路由和 OpenAPI。运行 python3 scripts/build-profile.py minimal --output /tmp/grasp-minimal --verify，替换构建名和输出目录可复验其他配置。
