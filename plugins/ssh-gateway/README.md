# SSH 接入

[ssh-gateway](plugin.yaml) 让本地 IDE 和终端以 `sbx-<id>` 连接项目沙箱。`full`、`headless` 和 `development` 包含插件，默认不监听。`minimal` 不编译监听器。所有产品的公钥仍由 [Identity](../identity/README.md) 管理，现有网关信息接口在未监听时返回 `{"enabled":false}`。

[Register](plugin.go) 严格读取 [配置](settings/config.go)。非空的 `GRASP_SSH_GATEWAY_*` 环境变量优先于 YAML。启用前须挂载只读主机私钥。更改监听地址或主机密钥后重启服务。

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
python3 scripts/build-profile.py minimal --verify --output "$(mktemp -d)/minimal"
```
