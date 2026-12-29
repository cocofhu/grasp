# 2026-12-29 工作区与项目删除确认

- 日期　2026-12-29
- 范围　`plugins/projects/{web,workspaces,locales,openapi}`、`plugins/agent-loop/execution/session`、`plugins/conversation/records/internal/store`、`plugins/sandbox/manager/resident`、`plugins/agent/web/components/agent/AgentCapabilitiesPanel.vue`、`plugins/sandbox/web/components/ProjectWake.vue`、`web/src/components/ui/{AppModal,AppSwitchRow}.vue`、`docs/content/{guide,en/guide}/workspaces.md`、`web/e2e/projects.spec.ts`、`web/src/lib/api/generated/openapi`
- 做了什么　从工具权限卡片抽出共用开关行，统一项目仓库选择、成员开发授权、预览和删除选项。工作区删除弹窗为两种提示预留相同高度。项目操作在独立弹窗展示资源摘要，点击项目名可展开明细。新建项目时仓库、分支和开关在宽屏同排，窄屏分两行，切换开关时保留分支输入。没有活动项目时，侧栏定时刷新不再重建已归档项目列表，避免丢失恢复和重试确认。删除前核对会话清单，关闭工作进程后再次检查资源。沙箱停止或恢复失败时，项目所有者可以额外确认放弃本地数据。常规删除和直接删除的确认及重试相互隔离。
- 为什么　勾选时文案换行会移动按钮。活跃会话和无法恢复的沙箱会阻止清理，笼统的冲突提示也让用户难以判断下一步。
- 如何验证　使用工作区、会话与沙箱管理的 Go 定向测试检查历史保留、级联删除、资源占用和中断重试。使用 Vitest、桌面及移动 Chromium 检查确认范围、弹窗位置和风险确认。同步 OpenAPI 类型。
