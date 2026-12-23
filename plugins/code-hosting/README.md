# 代码托管

[注册入口](plugin.go) 为每次安装创建一个 GitHub 引用客户端，通过 `code-hosting.github` 注入 Agent Loop。客户端不保存会话凭据。每次查询由调用方按当前授权的仓库选择凭据。启动阶段不发出网络请求，无后台任务或数据库表。

四个内置产品都使用仓库凭据。GitHub 和 GitLab 提供者按[接口约定](api/SEAM.md)处理仓库地址及凭据范围。Agent、Projects 与 Sandbox 使用公开的凭据规则。引用插件的 GitHub 来源可以单独裁剪。

从仓库根目录执行 `go test ./plugins/code-hosting/...` 验证注册、托管商契约及引用客户端。
