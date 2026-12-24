# 2026-12-23 插件就近声明模块归属，修复跨节点交付和工作区重试

- 日期为 2026-12-23。
- 范围包括 `architecture.json`、`plugins/*/architecture.json`、`plugins/*/plugin.yaml`、`internal/{buildmanifest,archguard,docguard,databasetest}`、`cmd/gen-plugins`、`.github/`、`plugins/{agent-loop,conversation,projects,sandbox,storage}`、构建脚本、文档与部署文件。
- 变更将 35 个逻辑模块归入插件及全局声明。子目录继承最近的模块，例外按包精确指定。表清单从模型注册生成。共享包使用同一份依赖清单，未使用的依赖会触发检查。修复明确拒收、撤回后的附件回收和跨节点文件通知，恢复原工作区来源并保留 Git 暂存意图。
- 原因是目录、模块和表的重复登记会掩盖配置漂移，精简构建也不应跳过入选插件的依赖检查。重试和跨节点交付需要以数据库记录和已发布的快照为准。
- 验证时按迁移前清单比对 256 个包、41 张表和 68 个路由前缀，检查完整和精简产品的依赖图。运行架构、文档、PR 规则、覆盖率、三种数据库、工作区和交付回归，并在 mini-infra 上复查实际构建。
