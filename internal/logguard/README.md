# Server 与 Gateway 业务日志

## 先还原一次失败

从 API 响应头取 `X-Request-ID`，按 JSON 字段 `request_id` 精确查询。先看 `http.request` 的 `svc`、`method`、`path`、`status`、`outcome`、`cost_ms`，再看同次调用里的业务事件。经过公共错误写入器的已注册错误还会带 `error_code` 和 `error_kind`。路径使用 Gin 路由模板，未匹配时使用 `unmatched`。

例如，创建会话返回通用冲突码时，先看 `conversation.create` 的 `stage` 和 `reason`。若原因为 `snapshot_unavailable`，继续查 `workspace.snapshot`。其中 `sandbox_open` 表示无法打开沙箱，`branch_mismatch` 表示分支不符，`member_index` 从 1 开始计数。已有日志缺少这些字段的历史请求不能事后还原。

| 要查的问题 | 事件和关联字段 |
| --- | --- |
| 创建、幂等重放或拒绝 | `conversation.create` 的 `outcome`、`stage`、`reason` |
| 复制、检出或保存失败 | `workspace.snapshot` 的 `reason`、`members` 和可选的 `member_index` |
| 轮次接收、执行、交付 | 从 `turn.admission` 取服务端分配的 `turn_id`，关联 `turn.execution` 和 `turn.delivery`。收到回执前失败时可能还没有编号 |
| 流式连接 | `gateway.dial` 记录客户端拨号失败，`gateway.stream.open` 记录握手，`gateway.stream.close` 记录异常结束。用 `operation_id` 跨轮次和网关查找，`hop` 区分入口和持有连接的网关 |
| 资源创建和启动 | `provider.call` 的 `operation`、`outcome`、`reason` 和 `cost_ms` |

`confirmation_missing` 只说明没有拿到确认，不能据此判定请求可以重试。握手成功也不代表业务已成功交付。

## 传播和数据边界

- Server 每次生成 UUID，忽略浏览器提供的编号。同一幂等键的两次请求各有编号。跨插件沿用请求的 `context.Context` 和 `log.Ctx(ctx)`，不要在业务 JSON、幂等摘要或数据库中保存请求编号。
- 私有请求使用共享 link 包传递编号。Gateway 在池密钥鉴权成功后才接受单个规范的 UUID v4。未配置密钥、探活、鉴权失败和非法编号均使用 Gateway 自己的编号。回收和异步任务保留原有生命周期，分离的轮次通过业务编号继续查找。这是日志关联机制，没有引入分布式追踪后端。
- 生产使用默认 JSON 输出和 info 级别。Server 记录失败和写请求摘要，普通读取从 2 秒起记录慢请求，排除 WebSocket 和 SSE。成功探活等低噪声路径在 debug 级别。Gateway 记录控制面请求摘要，成功探活在 debug 级别。提高日志级别会过滤较低级别事件。
- 使用固定消息和受控的原因分类。禁止原始 URL、查询参数、请求体、认证信息、用户输入、工具输出和原始异常文本。进程日志配置让 zerolog 的 `.Err` 仅输出类型。启动时识别到已移除的沙箱配置键或网关监听配置错误时，`reason` 保留固定迁移提示，排除配置值和异常包装文本。只有高熵内部标识可使用 `apperr.DiagnosticRef` 生成不可直接访问资源的短引用。不要对密码、用户名或短密钥使用该函数。请求、轮次和操作编号只作查询字段，不用作指标标签。

## 本地与 CI

在仓库根目录运行以下命令。前两项快速检查规则和日志输出，后两项复现 GitHub Actions 的竞态检测入口。

```sh
python3 internal/logguard/test-check-logging.py
python3 internal/logguard/check-logging.py
go test -race -count=1 -timeout 25m ./internal/logguard
go test -C sandbox-gateway/gateway -race -count=1 -timeout 25m ./internal/logguard
```

日志检查复用 GitHub Actions 已有的 `go-race` 矩阵，由 `ci-required` 汇总。Server、插件、共享清单或检查程序变更时，`server-rest` 通过 `TestServerLoggingContracts` 检查全部模块。仅修改 Gateway 时，`gateway` 通过 `TestGatewayLoggingContracts` 检查全仓静态规则、Gateway 和 link 契约。修改 link 时会触发两组。检查器的回归测试还直接用仓库的 `ci_plan.py` 验证这些路径会选中相应任务。

两个入口使用 Go 的 `race` 构建标签，与原有竞态测试共用编译缓存。单独执行 `go test ./internal/logguard` 只做静态检查。契约测试失败时，查看上述任务中报告的包名、测试名和失败原因。合并限制由仓库分支保护对 `ci-required` 的要求决定。

1. 新增 HTTP 操作时，检查实际挂载的路由和成功日志等级。更新 [Server 路由](../../plugins/http/router/testdata/access_policy.txt) 或 [Gateway 路由](../../sandbox-gateway/gateway/internal/api/testdata/access_policy.txt)。可选插件在精简构建中可以缺席。
2. [业务入口清单](testdata/operations.tsv) 逐项核对接收者名以 `Service` 结尾或名为 `GatewayClient` 的公开方法，范围是返回 error 或无返回值的方法。新增入口即使完全没有日志也会报错。评审时说明哪个已有边界记录它的结果。若公共入口无法解释业务决策，在决策处记录独立事件。
3. [日志调用清单](testdata/sites.tsv) 记录源文件、函数、规范化表达式和重复次数。CI 对比调用、拆开的文本字段和关键调用点。确认数据来源、请求上下文、失败分支和测试后再手工更新相应行。检查程序只读清单。敏感字段和缺失的关键调用仍会单独报错。
4. 在 [事件目录](testdata/events.json) 中为事件绑定实际的 Go 测试。包括成功与失败，用标记串验证脱敏，核对次数、级别、关联、状态和业务结果。CI 解析 `go test -count=1 -json`，按模块、包、测试名核对执行和通过记录。缺失、改名、重复、跳过或子测试跳过都失败。

静态检查扫描 `cmd/grasp`、`kernel`、`plugins`、`sandbox-gateway/gateway` 和 `sandbox-gateway/link` 的非测试 Go 源码。它依据语法、入口和事件清单工作，不能自动推断既有函数中新加的所有业务分支或经变量间接传入的数据含义。改动拒绝条件、后台任务和私有方法时，评审仍需核对具体原因和测试。CI 验证本地输出，线上采集、保留期限、访问权限和告警需在部署环境另行核对。
