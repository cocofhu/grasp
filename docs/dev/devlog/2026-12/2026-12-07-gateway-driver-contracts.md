# 2026-12-07（网关沙箱驱动共享契约）

- **日期** 2026-12-07。
- **范围** `sandbox-gateway/gateway/internal/driver` 的测试工具、四个提供者测试和扩展点说明。
- **做了什么** Docker、Kubernetes、E2B 和内存 fake 共用一组生命周期断言，覆盖查无、创建标识、库存、会话端口、停止、恢复和重复销毁。各测试使用现有的 CLI runner、client-go fake、本地 E2B 模拟器或内存驱动。
- **为什么** 固定网关使用的共同保证，同时保留各后端已有的就绪时机、错误及存储细节。对应 [#1491 第 6 步](https://github.com/cocofhu/grasp/issues/1491#issuecomment-7484846976)。
- **如何验证** 检查四个提供者的 `TestDriverContract`，运行网关 lint、vet 和全量覆盖门禁，并运行根门禁与文档检查。以发布基线复核生产接口、HTTP/模式金样与白名单。
