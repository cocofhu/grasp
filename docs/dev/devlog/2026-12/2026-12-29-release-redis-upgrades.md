# 2026-12-29 明确 Redis 故障验收与离线升级条件

- 日期为 2026-12-29。
- 范围为 `docs/dev/project-release.md` 和 `plugins/storage/FILE_STORAGE.md`。
- 分开描述设备登录启动检查、唤醒通知丢失和增量正文缺失。区分全新部署、清单内的离线增量升级和不支持的来源，补齐还原演练。
- 丢失通知时仍可读取的事件可以补读。正文缺失时只能读到连续位置。已有安装的升级取决于产品和结构校验。
- 对照四份标准构建配置、设备登录初始化和 `ProjectUpgradeSources`。验证使用 Redis 增量与恢复测试、存储 `TestAdditiveUpgrade`，不改部署脚本和迁移逻辑。
