# 2026-12-08 把 Visit 模型选择移入编排并清除领域环

- **日期** 2026-12-08。
- **范围** `server/internal/visitmodel`、Run 记录端口、Sandbox 语言、Project 仓库投影、`server/modules.json` 与 Visit HTTP 契约。
- **做了什么** 将原 Visit 选择校验交给编排层，Run 保存同一行的下一轮选择。通过应用层为共用 Sandbox 语言读取接入原 Solo 记录查询，Project 仓库投影拆出旧反向引用。登记四条原有浏览器与 Embed 操作。
- **为什么** 让 Run 和其他领域持有自己的记录，由编排层组织跨域读取，去掉领域环。
- **如何验证** 重放旧 Gin 40 份响应、Visit 守卫、Engine 启动选择、Solo 与沙箱语言、共享预览、三库模式快照及严格 oasdiff。
