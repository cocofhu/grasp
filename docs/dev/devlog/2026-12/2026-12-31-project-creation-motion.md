# 2026-12-31（项目创建动效和检出反馈）

- 日期：2026-12-31
- 范围：`plugins/projects/web/components/projects/ProjectCreat*.vue`、`plugins/projects/web/contracts/useProjects.ts`、`plugins/projects/locales`、`web/e2e/projects.spec.ts`、`CHANGELOG.md`
- 做了什么：用 SVG 和 CSS 绘制小猫接住代码文件的动画。每个仓库对应一段进度条和一个状态标记，收起再展开时沿用上次查询结果。前台等待超过半秒且默认工作区已就绪时，展示短暂的完成动画后进入项目。快速返回、检出失败和开启系统减弱动态效果的情况直接进入下一步。
- 为什么：原来的两个加载图标没有区分整体等待和仓库检出。插画提供持续的等待反馈，列表和进度条依照服务端结果更新，只有创建请求返回才能确认项目完成。
- 如何验证：运行项目管理、首页和词典相关测试，检查 OpenAPI、lint、类型及生产构建。用 Playwright 检查前台完成、后台继续、重新展开、键盘焦点和系统动态效果偏好。另在浅色、深色、窄屏和长名称下检查排版。
