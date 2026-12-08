# 2026-12-08（Solo 会话记录与历史契约）

- 日期：2026-12-08
- 范围：server/internal/solo、services、soloflow/httpapi、handlers、serverschema、router；server/openapi.yaml；Web API 类型。
- 做了什么：把会话读写、消息分页、引用查询、上下文命令和恢复标记收进 Solo 的记录模块。现有编排继续管理 FIFO、单 worker 与状态回调。HTTP 通过会话和消息 DTO 返回原先的结果，为已有的 12 个操作登记规范。
- 为什么：让 Solo 持有自己的两张表的读写接口，把跨模块事务的先后顺序交给原有编排。
- 如何验证：回放原 Gin 响应与嵌入附件的完整内容和字节范围，核对模型交接、队列及三种数据库模式和实际注册顺序，运行严格 oasdiff、OpenAPI 生成和相应的服务端、Web 检查。
