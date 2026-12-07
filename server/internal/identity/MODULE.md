# Identity

Identity 管理首次安装、账号、浏览器会话、工作流 API key 和用户 SSH 公钥。组合根通过 Identity 装配安装、会话和账号接口，以及工作流和 SSH 密钥服务。HTTP 入口在 httpapi，工作流 Bearer 中间件在 httpapi/apikey。

## 数据归属

Identity 拥有 installations、accounts、sessions、workflow_api_keys 和 user_ssh_keys。表在 internal/store，serverschema 通过 schema 按原启库顺序装配。首次启库在 Workspace 初始化之后、模式基线封存之前写入安装种子。启库和运行时使用同一安装标识。

账号版本负责会话撤销。首装的安装码核销、首位管理员和会话创建使用同一事务。账号变更在原 revision 锁内执行，账号更新和会话删除一起提交。令牌的明文只在原发放路径出现。

## 调用方

- HTTP 和浏览器代理沿用原同源检查、Cookie、登录限流和会话上下文。连接检查保留原轮询、超时和关闭条件。
- 工作流 API key 的管理入口校验工作流并使用 Identity 的密钥契约，存在查询由 Workflow 所有方提供。独立的 Bearer 中间件只接受对应工作流的令牌。
- Identity 使用平台 SSH 公钥解析。组合根把 Identity 的公钥定向授权结果交给原 SSH gateway，撤销仍关闭相应 fingerprint 的连接。

## 验证

在 server/ 运行 go test ./internal/identity/...。真实 SQLite 和内存替身共用会话契约。handler 的 40 份 HTTP 金样覆盖真实路由和既有 Bearer 拒绝，database 的 SQLite、MySQL 和 PostgreSQL 快照检验表结构和现场启库行为。
