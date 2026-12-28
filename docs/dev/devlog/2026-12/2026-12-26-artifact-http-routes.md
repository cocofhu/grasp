# 2026-12-26（由产物插件装配 HTTP 路由并处理文件响应）

- 日期：2026-12-26
- 范围：`plugins/artifact`、`plugins/http`、`plugins/reference/routes`、`cmd/grasp`。
- 做了什么：由产物插件注册目录、会话、嵌入和诊断路由。原件、下载和已授权的引用共用版本文件响应。引用路由校验目标会话和凭据，指定所附版本。移除 HTTP 宿主的产物专用装配和文件响应，更新生成清单及可选插件测试。
- 为什么：让产物与引用对文件名、长度、范围、缓存和关闭文件使用相同规则。保留原有用户和会话校验，防止查询参数覆盖引用的固定版本。
- 如何验证：执行 `go run ./cmd/gen-plugins -check`，再执行 `go test -count=1 ./plugins/artifact/httpapi ./plugins/artifact/routes ./plugins/reference/routes ./plugins/http/handlers ./cmd/grasp ./plugins/http/router -run 'Test(.*Artifact.*|DownloadReference.*|Doctor.*|CompiledRuntimeBindings|RoutesContract)$'`。关注同一文件两版的完整、区间、越界和未授权响应，以及带不同 revision 参数的固定版本引用。
