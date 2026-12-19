# 2026-12-19（项目侧栏显示和文档字体校验）

- **日期**　2026-12-19
- **范围**　`web/src/components/projects/ProjectTree.vue`、`web/src/components/projects/ProjectBranch.vue`、`web/src/locales/`、`web/src/views/DashboardView.test.ts`、`docs/site/assets/fonts/grasp-hans-docs.woff2`
- **改动**　侧栏默认工作区名跟随界面语言，自定义名称原样显示。模型名过长时省去与图标重复的提供商名，悬停仍显示完整编号。按文档构建报告补齐中文字体子集。
- **原因**　默认工作区首次建库时使用中文名。实际使用中，长模型名和会话标题会同时被截断。文档构建恢复漫画缓存后还会检查漫画中的汉字，本地不加载图片时漏检了部分字形。
- **验证**　前端构建、lint、项目与首页单元测试通过。用体验站验证中英文侧栏、项目折叠和会话实时连接。构建 1,064 页文档，并用现有字形校验函数验证 500 集漫画文字及构建报告中缺少的 461 个字符。
