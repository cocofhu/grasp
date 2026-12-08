# Project 模块

Project 管理供 Solo 会话和 Workflow 使用的 Git 仓库，包括克隆地址、凭据和提交作者。

- `api` 提供仓库值和仓库目录操作。Workflow 通过存在性接口校验绑定，Engine 通过读取接口冻结已选仓库。Solo 通过同一个目录服务读写仓库及冻结选择。
- `internal/app` 负责规范化输入、排序和冻结仓库。Git 凭据校验与 Runtime 复用 Codehosting 的协议、来源与范围匹配。Runtime 和 Sandbox 查询当前提交作者和凭据。
- `internal/store` 持有 Project 数据行。Lifecycle 的 Project 删除工作单元先由 Workflow 清理默认绑定，再由 Project 删除仓库。已启动的 Run 和 Solo 会话仍保有各自克隆时的仓库快照。
- Solo 按会话所有者的表读取活动数量。HTTP 项目详情根据同一冻结仓库清单计数。
- `schema` 在原注册位置交付 Project 行。集成测试通过 `projecttest` 写入固定的仓库数据。
