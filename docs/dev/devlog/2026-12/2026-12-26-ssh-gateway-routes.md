# 2026-12-26 SSH 网关状态接口和本地 IDE 入口随插件裁剪

- 日期：2026-12-26
- 范围：`plugins/{ssh-gateway,http,identity,sandbox}`、`cmd/{gen-plugins,grasp}`、`web`、`scripts/build-profile.py`
- 做了什么：将状态路由、OpenAPI、状态缓存、连接提示和本地 IDE 控件移入 SSH 插件。权限展示与接入验证使用同一份当前管理员限制。公钥页和沙箱信息面板按注册的组件展示可选能力。
- 为什么：未选用插件的产品无需请求网关状态。保留插件但关闭监听时，用户仍能区分网关未开启、公钥缺失和权限受限。
- 如何验证：用 `go test ./cmd/grasp -run 'TestCompiledSSH|TestSSHGateway|TestCompiledRuntimeBindings' -count=1` 验证启用和禁用。临时源码树按 `without-ssh-gateway.yaml` 仅移除网关，裁剪前后产品清单和 OpenAPI 一致。重新编译后登录，确认状态路由返回 404、账户可增删和查询自己的公钥、终端能收发、浏览器 IDE 代理可用，且其他用户无法访问。两种构建均验证前端组件和打包产物。
