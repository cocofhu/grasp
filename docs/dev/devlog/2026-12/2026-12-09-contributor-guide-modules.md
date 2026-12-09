# 2026-12-09（贡献指南补充模块架构下的提交方式）

- 日期：2026-12-09
- 范围：`CONTRIBUTING.md`、`AGENTS.md`、`docs/content/guide/modules.md`、`docs/content/en/guide/modules.md`、`.gitattributes`
- 做了什么：`CONTRIBUTING.md` 新增“在模块架构下提交”一节，说明新代码放哪个模块、何时登记 `modules.json` 和 OpenAPI、守卫失败时怎么处理、例外标签由维护者添加，以及 fork PR 拿不到密钥时 Agent 握手测试会跳过；仓库结构改用 `grasp/` 并补上 `plugins/`、`codingtools/`。`AGENTS.md` 与中英文模块指南写明模块边界由守卫检查而非编译器保证，并列出三处现状缺口：存量的跨模块实现包引用、`Handle.Connection()` 不加入调用方事务、`api` 类型尚无 JSON 往返测试。英文指南删除已退役的 `services` 说法。`.gitattributes` 标记三库模式快照、编码工具与插件的生成注册文件、OpenAPI 生成类型，删除已不存在的 `services/testdata`。
- 为什么：推广后会有外部贡献者，新规则此前只写在 `AGENTS.md` 中，部分说法与代码不符（#1650）。
- 如何验证：`go test ./internal/docguard ./internal/i18nguard`；`git check-attr linguist-generated` 核对新增模式；文档站点构建。
