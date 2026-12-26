# 安装身份、账户与权限

[Identity](plugin.yaml) 为当前节点确定所属安装，提供账户认证、成员权限、安装设置、用量和审计服务。所有构建配置都包含它。排查“谁可以访问某个资源”时，先看账户和资源所属模块的检查，再查看审计记录。

[Register](plugin.go) 从 `Inputs.Storage` 取得 `storage` 能力，从 `Inputs.UsageBucket` 取得账本对象存储。`Outputs.Service` 以 `identity` 的名称供 Redis 使用，`Outputs.CheckMembership` 以 `identity.membership` 供会话服务校验成员。MCP 通过 `identity.audit` 接收记录接口。HTTP 还接收账户、设置、审计查询和嵌入票据接口，Sandbox 接收[容量策略](installation/api/capacity/lock.go)。Sandbox 和 Agent Loop 通过同一个[用量上报接口](usage/api/usageinput/report.go)分别提交实时执行和恢复时收到的报告。容量策略通过调用者的事务读取安装限制和空闲时间，并与设置更新共用一把锁。令牌账本的关闭动作通过 `env.OnStop` 登记。

[账户路由](accounts/httpapi/accounts_routes.go) 和[安装设置路由](routes/routes.go) 在本插件登记。SSH 网关状态由[同一个缓存](web/contracts/useSSHGateway.ts)为密钥页面和沙箱信息面板提供。

## 账户标识和资源归属

Identity 是当前产品的必需插件。[账户主键](accounts/internal/store/account.go)使用不可修改的用户名，停用后仍然保留。其他插件可以保存这个稳定标识，不直接访问账户表。`identity.membership` 确认账户有效性，项目、会话和执行权限分别由资源所属服务检查。仅替换认证方式时需要保持本地标识稳定。替换整个插件还需要满足安装、容量、审计、用量与分享等已选能力的契约。

## 从启动到关闭

[New](service.go) 接收启动上下文、`Inputs.CurrentConfig`、用量报告存储 `Inputs.UsageBucket` 和数据库服务 `Inputs.Storage`。该函数每次从同一份最新快照中提取[会话时长、SSH 管理员限制和安装容量默认值](settings/settings.go)，不传递数据库口令或 Runner 连接信息。创建账户服务后读取安装 ID，缺失时终止启动。`TenantID()` 供 Redis 等调用方区分不同安装。

[用量模块](usage/MODULE.md) 先尝试将报告写入 S3 的 `usage/reports/`，再独立尝试写入数据库。数据库凭收据幂等入账，控制器可重放未确认报告。两处均不可用时，当前进程保留报告并重试。

## 按问题找代码

- [账户与成员](accounts/MODULE.md) 检查登录、权限和账户变更。[审计模块](audit/MODULE.md) 记录变更的操作者与目标。
- [安装设置](installation/MODULE.md) 管理安装级策略和容量。[分享模块](share/MODULE.md) 处理分享访问范围。
- 初次安装时，账户和安装模块通过清单中的 `seeds` 初始化数据。

## 登录与设置页面

[浏览器入口](web/plugin.ts) 登记登录、账户、SSH 密钥、设置首页和审计页面。设置菜单中的凭据与模型配置由 [Agent](../agent/web/plugin.ts) 登记，仓库由 [Projects](../projects/web/plugin.ts) 登记。其他插件通过 [useInstallationContext](web/contracts/useInstallationContext.ts) 读取安装状态，通过[公开客户端](web/contracts/client.ts)使用账户、安装与 SSH 操作。具体请求在 [web/api](web/api/)。

[OpenAPI](openapi/paths/) 分别描述账户、安装、审计及嵌入票据操作。`/ssh-gateway` 由 [Sandbox](../sandbox/openapi/paths/sshgateway.yaml) 描述。[浏览器词典](locales/) 维护登录、账户、安装、审计、路由和[错误码](errors.yaml)对应的文本。

## 边界与评审

身份服务确认当前操作者及其账户是否有效，项目与会话各自判定资源访问范围。当前 [Subject 的值来自用户名](accounts/httpapi/connection.go)，新增认证来源时要明确同一主体的关联规则。复核禁用账户后已排队任务的行为，并保证账户变更和对应审计同成同败。

## 验证

前端测试使用 [Web 工程](../web/README.md) 的依赖，首次运行前在仓库根目录执行 `npm --prefix web ci`。

在仓库根目录验证账户变更与审计记录的一致性。

```bash
go test ./plugins/identity -run '^TestAccountMutationRequiresAudit$' -count=1
(cd web && npm test -- ../plugins/identity/web/views)
```
