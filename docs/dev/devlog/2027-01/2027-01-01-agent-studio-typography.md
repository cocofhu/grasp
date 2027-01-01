# 2027-01-01 调整 Agent Studio 中文标题和页签字重

- 范围包括 `plugins/agent/web/views/AgentStudioView.vue`、`plugins/agent/web/components/agent/` 和 `web/public/fonts/`。
- 浏览器原先用常规中文字体合成粗体，小尺寸下笔画拥挤。智能体名称改用中等字重，桌面端 20px、移动端 18px。页签和切换列表仅强调选中项，MCP 卡片用常规字体显示地址。
- 沿用官网字体的裁剪脚本，从 IBM Plex Sans SC Medium 提取智能体和通用界面中文文案的 599 个字符。字体按需加载，未收录的字由系统字体补齐。字体来源、许可和重建方式见 `web/public/fonts/NOTICE.md`。
- 生产构建通过，相关 11 个测试文件共 158 项测试通过。在本地模拟数据预览中用 Chromium 核对实际渲染字体，检查亮暗主题、320 至 1440 像素宽度、中英文混排、长名称和字体请求失败时的回退。验证了切换智能体、图标自动保存和刷新。
