# 2027-01-01 项目切换器定位与预览操作回归

- 日期：2027-01-01
- 范围：`web/e2e/projects.spec.ts`、`plugins/projects/web/views/ProjectPreviews.vue`、`cmd/grasp/serverschema`、`plugins/storage/database/contract_upgrade_test.go`
- 做了什么：等移动端导航抽屉平移结束再测量内容。自动截图开关留在项目设置，预览卡片保留会话、缩略图和停止操作。按主分支和合并后的五个构建配置重新配对产品标识，保留预览移除路由上线前后的升级测试。
- 为什么：抽屉滑动时箭头已经可见，横坐标仍在变化。主分支增加预览操作菜单和删除预览路由，分别影响按钮定位和产品标识。两条新增路由都不改变数据表。
- 如何验证：移动 Chromium 的切换器用例连续通过五次。检查预览设置、缩略图菜单、停止预览和项目删除提醒，运行项目 Web 单测、OpenAPI 检查、服务端构建配置和存储契约测试。
