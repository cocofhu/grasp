# 2026-12-09 Agent Studio 一次保存多个文件只记一个版本

- 日期：2026-12-09
- 范围：`server/internal/agentcatalog/internal/app/workspace_vcs.go`、`agent_revisions.go`、`studio_save_vcs_test.go`。
- 做了什么：`CommitStudioSave` 把一次保存的全部改动写入同一个版本，版本元数据列出每个写入和删除的路径。返回的版本列表只含这一个 SHA。
- 为什么：原实现按路径循环提交，但每次提交都暂存整个工作区。第一次提交已包含全部文件，第二次面对干净工作树报 `cannot create empty commit`，接口返回 `500 vcs_failed`，版本元数据只记录了第一个路径。 [#1570](https://github.com/cocofhu/grasp/issues/1570)
- 如何验证：新增同一保存中修改两个文件并删除一个文件的用例，修复前复现原错误，修复后通过并核对版本元数据与文件内容。`agentcatalog` 全部测试、handlers 中 Agent 相关用例、`go vet` 与 `golangci-lint` 通过。前端按 `changes` 过滤单文件历史，每个受影响文件都能看到这次保存。
