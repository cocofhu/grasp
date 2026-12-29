# 项目主页可查看沙箱负载，并按时间范围查看 CPU、内存、工作区磁盘和网络统计。

2026-12-28 · #2016

- Scope — sandbox-gateway/link, sandbox-gateway/sandbox, plugins/sandbox, plugins/http, plugins/projects, cmd/grasp, web
- Change — 项目主页可查看沙箱负载，并按时间范围查看 CPU、内存、工作区磁盘和网络统计。
- Reason — Collect once per running sandbox without waking a sleeping guest.
- Verification — Runner, link and Gateway tests, Redis lease and SQL rollups, database upgrade, desktop and mobile ECharts.
- Review — 完整读取 7 天的 2,016 个五分钟桶。采集退出时按持有者释放 Redis 租约，接管后的新租约不受影响。
- Verification — Added stream replay, resident replacement, lease cleanup and project deletion tests. Idle and allocation fixtures use UTC timestamps to match the primary clock.
