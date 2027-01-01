# 账户与权限

[Identity](plugin.yaml) 提供账户认证、成员权限、系统设置和审计服务。所有构建配置都包含它。排查“谁可以访问某个资源”时，先看账户和资源所属模块的检查，再查看审计记录。

[Register](plugin.go) 从 `Inputs.Storage` 取得 `storage` 能力。`Outputs.CheckMembership` 以 `identity.membership` 供会话服务校验成员。MCP 通过 `identity.audit` 接收记录接口。HTTP 还接收账户、设置和审计查询接口，Sandbox 使用[沙箱配额锁](installation/api/capacity/lock.go)协调各副本的沙箱创建和恢复。每个副本从启动配置读取沙箱上限、内存、空闲回收时间和 Agent 超时。

[账户路由](accounts/httpapi/accounts_routes.go) 和[安装设置路由](routes/routes.go) 在本插件登记。账户公钥管理独立于 SSH 接入插件。公钥页面通过 `identity.sshKeys` 接收可选的连接提示。

## 账户标识和资源归属

Identity 是当前产品的必需插件。[账户主键](accounts/internal/store/account.go)使用不可修改的用户名，停用后仍然保留。其他插件可以保存这个稳定标识，不直接访问账户表。`identity.membership` 确认账户有效性，项目、会话和执行权限分别由资源所属服务检查。仅替换认证方式时需要保持本地标识稳定。替换整个插件还需要满足安装、容量和审计等已选能力的契约。

## 启动与首次管理员设置

[New](service.go) 从启动配置读取[会话时长和沙箱参数](settings/settings.go)。同一套服务的副本和 `setup-code` 命令通过 `GRASP_REDIS_URL` 连接同一个 Redis 逻辑库。

账户表为空时可创建首位管理员。运行 `setup-code` 生成一次性设置码，Redis 保存摘要 30 分钟。重新签发会替换旧摘要。首次创建管理员、签发会话和写入审计在同一数据库事务中完成，成功后删除摘要。禁用活跃管理员或撤销其权限时，副本使用单独的 Redis 锁检查是否还存在其他活跃管理员。

安装信息通过 [Usage 的查询接口](../usage/api/queries/reader.go) 按来源读取用量。Identity 提供[价格设置和未知模型别名](installation/api/pricing/settings.go)。报告写入、恢复、统计与计价由 [Usage](../usage/README.md) 管理。

## 按问题找代码

- [账户与成员](accounts/MODULE.md) 检查登录、权限和账户变更。[审计模块](audit/MODULE.md) 记录变更的操作者与目标。
- [系统设置](installation/MODULE.md) 在 `settings` 表保存名称、描述、未知模型显示名和品牌文案，运行参数仅供查看。
- 首次启动时，设置模块通过 `seeds` 写入默认名称。重启保留已有值。

## 登录与设置页面

[浏览器入口](web/plugin.ts) 登记登录、账户、SSH 密钥、设置首页和审计页面。设置菜单中的凭据与模型配置由 [Agent](../agent/web/plugin.ts) 登记，仓库由 [Projects](../projects/web/plugin.ts) 登记。其他插件通过 [useInstallationContext](web/contracts/useInstallationContext.ts) 读取安装状态，通过[公开客户端](web/contracts/client.ts)使用账户、安装与公钥操作。具体请求在 [web/api](web/api/)。

[OpenAPI](openapi/paths/) 描述账户、公钥、安装和审计操作。[浏览器词典](locales/) 维护登录、账户、安装、审计、路由和[错误码](errors.yaml)对应的文本。

## 边界与评审

身份服务确认当前操作者及其账户是否有效，项目与会话各自判定资源访问范围。当前 [请求上下文携带已登录的用户名](accounts/httpapi/connection.go)，新增认证来源时要明确同一主体的关联规则。复核禁用账户后已排队任务的行为，并保证账户变更和对应审计同成同败。

## 验证

前端测试使用 [Web 工程](../web/README.md) 的依赖，首次运行前在仓库根目录执行 `npm --prefix web ci`。

在仓库根目录验证账户变更与审计记录的一致性。

```bash
go test ./plugins/identity -run '^TestAccountMutationRequiresAudit$' -count=1
(cd web && npm test -- ../plugins/identity/web/views)
```
