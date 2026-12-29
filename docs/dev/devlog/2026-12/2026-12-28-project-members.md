# 项目支持管理成员与角色，共享项目可查看工作区概况。已有完整安装请离线执行 grasp upgrade-projects。

2026-12-28 · #2013

- Scope — plugins/projects, plugins/storage/database, cmd/grasp, web
- Change — 项目支持管理成员与角色，共享项目可查看工作区概况。已有完整安装请离线执行 grasp upgrade-projects。
- Reason — Separate grants from execution ownership and private conversation access.
- Verification — Cross-node roster tests, installation and interruption checks with PostgreSQL, MySQL and SQLite, plugin type checks.
- Review — 成员与监控读取不再申请项目写锁。共享项目按批次加载工作区，并在每次请求内复用同一所有者的账号检查。
