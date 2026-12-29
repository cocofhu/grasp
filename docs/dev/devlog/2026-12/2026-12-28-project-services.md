# 项目所有者可在项目页管理前台服务、查看本次运行的日志，并在页签间保留 Shell。

2026-12-28 · #2017

- Scope — projects, sandbox, runner, gateway
- Change — 项目所有者可在项目页管理前台服务、查看本次运行的日志，并在页签间保留 Shell。
- Reason — Manual app ports do not identify a supervisor or a process group. Fence starts by Runner epoch and definition revision.
- Verification — Go receipt, directory and port tests, two-controller definition tests, SQL upgrades, desktop and mobile Playwright.
- Review — 已停止或已回收的沙箱允许修改和移除服务。用 Runner 实际发出的停止信号区分主动停止与进程崩溃，保留原有的运行回执校验。
- Verification — 通过测试网关验证启动、状态、日志和停止回执，确认运行中不能重复启动、修改或移除服务。
