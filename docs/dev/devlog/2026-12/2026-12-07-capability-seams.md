# 2026-12-07（服务端能力扩展点约定）

- 日期：2026-12-07
- 范围：`AGENTS.md`、`server/modules.json`、`server/internal/archguard`、`docs/content/guide/modules.md`、`docs/content/en/guide/modules.md`、`docs/dev/seam-template.md`
- 做了什么：约定扩展点的定义、提供者与使用方，登记到模块清单并由 archguard 检查。用独立的 formatter 样例展示显式装配与契约测试覆盖，补充中英文模块指南和定义包文档模板。
- 为什么：让可替换实现的依赖、选择配置与共有行为在代码和测试中可见，为 #1491 后续各能力迁移提供统一入口。
- 如何验证：运行 archguard 的正反例与 formatter 样例契约。文档安装、4 项漫画测试、1,064 页站点构建和 npm 高危与严重漏洞审计通过。
