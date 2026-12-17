# 2026-12-15（表单编辑规则和技能时保留其他 frontmatter 字段）

- 日期：2026-12-15
- 范围：`web/src/lib/shared/frontmatter.ts`、`web/src/components/agent/MarkdownSplitEditor.vue`、`web/src/lib/agent/agentCreateWizard.ts`，以及对应测试
- 做了什么：修复 #1760。
  - 新增 `updateFrontmatter`。表单保存时只改写值确实变化的受管字段（规则是 `description`、`alwaysApply`，技能是 `name`、`description`），其他行原样保留，包括 `globs`、多行 `paths`、`allowed-tools`、未知字段、注释和 CRLF 换行。多行值按一个字段整体替换或保留。
  - 原文没有 `alwaysApply` 时，只有用户打开开关才写入。
  - 字符串值按 JSON 字符串写出（也是合法的 YAML 双引号字符串），解析时按同样规则还原。
  - 创建向导生成身份规则和技能模板时改用 `buildFrontmatter`，和编辑器用同一套转义。这是防御性修改：Agent 名称目前只允许字母、数字、`_`、`-`，界面上写不出无效 YAML。
- 为什么：原来的表单用 `description`、`alwaysApply`、`name` 重建整段 frontmatter，其他字段全部丢失。带 `paths` 的条件规则保存一次后，在 Claude Code 和 CodeBuddy 中会变成常驻规则；原文没有 `alwaysApply` 的规则会被加上 `alwaysApply: false`；含双引号的描述会写出无效 YAML，DeepSeek Harness 合并常驻规则时会整体报错。
- 如何验证：
  - `frontmatter.test.ts` 新增 9 个用例覆盖上述情况；`MarkdownSplitEditor.test.ts` 新增组件测试，在原代码上失败、修复后通过。
  - 在本地启动后端和本分支前端，在 Studio 表单中修改带 `paths`、`globs`、注释、未知字段的规则和带 `allowed-tools` 的技能并保存，通过接口和磁盘读回：只有改动的行变化，原值为 `false` 且未拨动开关时保持 `false`。把编辑器两个文件换回 upstream/main 后重复同样操作，上述字段全部丢失，含引号的描述被后端 `alwaysApplyRule` 解析报错。
  - 保存结果用后端 `alwaysApplyRule` 解析全部通过；ESLint、`vue-tsc` 和 Agent 相关单元测试通过。
  - 未覆盖：源码视图编辑、手机端布局，以及在真实沙箱中启动编码工具确认规则加载。
