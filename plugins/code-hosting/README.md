# 代码托管

[注册入口](plugin.go) 通过 `Outputs.GitHub` 提供 GitHub API 地址。选择 [GitHub 引用来源](../reference/parts/github/) 时，该来源创建客户端，并按当前授权的仓库获取凭据。启动阶段不发出网络请求，无后台任务或数据库表。

四个内置产品都使用仓库凭据。GitHub 和 GitLab 提供者按[接口约定](api/SEAM.md)处理仓库地址及凭据范围。Agent、Projects 与 Sandbox 使用公开的凭据规则。引用插件的 GitHub 来源可以单独裁剪。

## 接口与文案

[清单](plugin.yaml) 声明服务端能力。仓库凭据规则通过 [Go 接口](api/) 复用。浏览器里的仓库表单由 [Projects](../projects/README.md) 提供，引用搜索的 HTTP 路径由 [Reference](../reference/openapi/paths/reference.yaml) 定义。代码托管插件无需单独登记网页或 OpenAPI 路径。

[服务端消息](messages/) 负责生成查询提示，引用插件的[错误清单](../reference/errors.yaml)和[浏览器词典](../reference/locales/)共同定义用户能看到的错误。

## 边界与评审

托管商负责解释仓库地址与凭据适用范围，引用来源负责查询和分页，Agent 管理凭据生命周期。项目通过 [RepositoryAccess](api/github.go) 封装仓库绑定和凭据解析。仅在安装 GitHub 引用来源时构造查询适配器，每次查询按当前绑定解析。单独关闭该来源时，产品保留仓库克隆和拉取所需的凭据规则，裁掉引用查询和令牌选择逻辑。

## 验证

在仓库根目录验证注册和托管商契约。GitHub 引用客户端的测试位于 [Reference 的 GitHub 来源](../reference/parts/github/)。

```bash
go test ./plugins/code-hosting/... ./plugins/reference/parts/github/... -count=1
```
