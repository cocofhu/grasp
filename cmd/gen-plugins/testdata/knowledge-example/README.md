# Knowledge 插件验收

在 Grasp 仓库根目录运行以下命令。需要仓库指定的 Go、Node.js、Python 3 和 Bash 环境。

```bash
bash cmd/gen-plugins/testdata/knowledge-example/verify.sh
```

脚本在临时目录复制已跟踪源码，复用已安装的前端依赖。整个流程使用独立 SQLite 数据库。真实产品增加持久化模型时还需要为 MySQL 和 PostgreSQL 生成结构快照。

- [插件目录](plugins/knowledge) 包含生产代码、数据表、声明、接口契约、页面和翻译。示例插件不在正式产品清单中。
- 安装时在临时副本的 `plugins/http/router/testdata/access_policy.txt` 中登记 `slow-read GET /api/knowledge`。路由契约测试会核对实际挂载的端点和日志策略，移除插件时还原清单。
- [集成测试](cmd/grasp/knowledge_test.go) 在 `MCP.Connect` 绑定会话权限前注入一个测试会话，随后按服务端顺序启动节点插件、项目和后台任务。HTTP 通过真实安装流程获取登录 Cookie。匿名 HTTP 请求和未获授权的 MCP 调用均不能执行查询。授权后交替调用 HTTP、MCP、HTTP，三次查询命中同一条文档，计数依次为 1、2、3。
- 删除插件和测试后，脚本重新生成并构建。它会比对产品清单、OpenAPI、SQLite 快照，检查依赖、授权候选、工具绑定、路由和页面产物都已移除。

新插件只需声明自己的服务和能力。产品源文件中需要选择它，数据库和 Web 契约按仓库流程生成。宿主代码不需要增加搜索方法。

## 如何单独构建

[插件说明](plugins/knowledge/README.md#build-the-sqlite-example)列出了手工构建步骤。生成所选产品后编译服务端，再生成 Web 接口类型并构建网页。使用独立空库验证。Storage 会根据选中的模型创建 `knowledge_documents` 表，SQLite 快照只用于测试。
