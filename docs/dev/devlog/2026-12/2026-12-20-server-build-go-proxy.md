# 2026-12-20（服务端镜像构建时切换 Go 模块代理）

- 日期为 2026-12-20，范围为 `server/Dockerfile`。
- [PR #1788](https://github.com/cocofhu/grasp/pull/1788) 的 `server-image` 和 `restart-reattach` 都在下载 Go 模块时收到 HTTP 502。原来的逗号分隔配置遇到 502 会直接退出，重新构建时仍会失败。
- 插件选择、沙箱运行时打包和服务端编译共用一个 Go 构建阶段。首选源仍为 `goproxy.cn`，使用竖线分隔的备用源 `proxy.golang.org`，保留原来的校验服务和直接下载选项。运行镜像的入口和依赖不变。
- 用本地 HTTP 服务模拟首选源持续返回 502，在空模块缓存中分别下载出错的 AWS SDK 和 Smithy 依赖。旧配置两次都失败，新配置两次都成功，随后全量 `go mod download` 和 `go mod verify` 均通过。使用 `server/Dockerfile` 构建时，两个依赖下载步骤和插件生成均通过。
