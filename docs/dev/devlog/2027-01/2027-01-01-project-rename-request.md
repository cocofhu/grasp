# 2027-01-01 项目重命名请求归入项目状态包

- 日期：2027-01-01
- 范围：`plugins/projects/workspaces/api/projectstate`、`plugins/projects/workspaces`
- 做了什么：项目重命名使用 `projectstate.RenameInput`，工作区重命名沿用 `api.RenameSpaceInput`。HTTP 路径、请求字段、修订号检查和响应不变。
- 为什么：主分支新增删除范围类型后，工作区 API 已有 40 个导出名称。项目和工作区各自维护修订号，把项目请求与项目生命周期放在一起，避免在工作区接口增加重复的字段定义。
- 如何验证：运行架构检查、项目和工作区重命名测试、项目生命周期测试及工作区包 lint。
