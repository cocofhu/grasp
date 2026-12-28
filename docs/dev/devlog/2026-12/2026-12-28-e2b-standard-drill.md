# 2026-12-28 正式 E2B 模板的恢复演练

- 日期为 2026-12-28。
- 范围包括 `scripts/e2b-recovery-smoke.py`、`scripts/e2b_drill.py`、`scripts/test-e2b-recovery.py` 和 `sandbox-gateway/deploy/e2b` 的演练夹具及说明。
- 实机报告显示标准模板预建了 0755 工作区。原演练在注入故障前等待 0700 超时。现在仅在首次写入时设置 0700，恢复时严格只读核对内容、模式及属主。夹具也预建 0755 目录。
- 独立检查 standard 规格及容量下限，按创建响应限定提供方写请求，核对完整变更顺序及删除。手动唤醒在本轮 PostgreSQL 目标行仍待确认时发出，随后释放共享行锁再等待回复。
- 通过 `python3 -B scripts/test-e2b-recovery.py -v`、模板准备和 Compose 离线回归。真实 Embed 的修订后结果由独立临时机操作者另行记录。
