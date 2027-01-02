# SSH 接入

[ssh-gateway](plugin.yaml) 让本地 IDE 和终端以 `sbx-<id>` 连接项目沙箱。`full`、`headless` 和 `development` 包含插件，默认不监听。`minimal` 省略监听器、状态路由、OpenAPI 操作和本地 IDE 入口。各产品的公钥均由 [Identity](../identity/README.md) 管理。内置终端和浏览器 IDE 由 [Sandbox](../sandbox/README.md) 提供。

选用插件后，已登录用户可查询 [`GET /api/ssh-gateway`](routes/routes.go)。未监听时返回 `{"enabled":false}`。监听期间返回绑定的端点、主机指纹、当前管理员限制和调用者的权限及公钥状态。详见 [OpenAPI](openapi/paths/sshgateway.yaml)。[页面组件](web/plugin.ts) 在公钥页和沙箱信息面板之间[共享状态请求](web/composables/useSSHGateway.ts)，退出登录时清空缓存。

[Register](plugin.go) 严格读取 [配置](settings/config.go)。非空的 `GRASP_SSH_GATEWAY_*` 环境变量优先于 YAML。启用前须挂载只读主机私钥。更改监听地址、主机密钥或管理员限制后重启服务。

```yaml
plugins:
  ssh-gateway:
    enabled: true
    listen: "127.0.0.1:2222"
    host_key_path: /run/grasp-keys/gateway
```

项目恢复后才绑定端口。Identity 校验公钥与账号，登录和定期复核时应用当前管理员限制。[Sandbox](../sandbox/api/sshaccess/lease.go) 校验归属、唤醒沙箱并负责续租。连接建立后记录项目审计。HTTP 通过只读接口取得正在监听的地址与主机指纹。启动失败会回滚，关停时撤销回调、断开连接、释放租约并等待后台任务退出。通道规则见 [SSH 模块](ssh/MODULE.md)。

从仓库根目录验证插件生命周期、OpenSSH 客户端、真实租约和裁剪构建。构建脚本只复制 Git 已跟踪的文件。

```bash
go test -race ./plugins/ssh-gateway/... -count=1
go test ./cmd/grasp ./plugins/sandbox/manager/resident -run 'TestSSH|TestCompiledSSH' -count=1
python3 scripts/build-profile.py without-ssh-gateway --verify --output "$(mktemp -d)/product"
python3 scripts/build-profile.py minimal --verify --output "$(mktemp -d)/minimal"
```
