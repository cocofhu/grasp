# 2026-12-07（每周变异测试与代码健康度）

- 日期：2026-12-07
- 范围：`.github/workflows/{mutation,code-health,ci}.yml`、`.github/scripts/{weekly-quality-tool.sh,code_health.py,test-code-health.py}`
- 做了什么：增加每周和手动变异测试及健康度报告，汇报存活变异体、文件热点、模块共同修改频率、重复代码和架构白名单变化。Archguard 包列入执行范围，只有 Go 测试文件和夹具时记为零个可变异文件。
- 为什么：持续观察测试断言效果和代码维护成本。定期任务独立于合并门禁，健康度脚本的离线回归进入 `gate`。
- 如何验证：`python3 .github/scripts/test-code-health.py` 使用本地 Git 数据验证报告。检查工作流与 shell，运行固定版本的变异测试和两个重复代码报告工具。
