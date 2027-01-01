# Excalidraw 图表插件

该插件在 [diagrams 构建配置](../../profiles/diagrams.yaml) 中启用，提供会话产物编辑器、保存路由和一个可单独授权的工具。默认产品保持原有选择。

```sh
python3 scripts/build-profile.py diagrams --output /tmp/grasp-diagrams --verify
```

`diagrams` 使用独立的 `DataID`，请使用新安装验证。不要直接替换已有 `full` 安装的二进制文件。没有新增数据表。为本地开发环境生成选中配置可使用 `go run ./cmd/gen-plugins -manifest profiles/diagrams.yaml`，结束后运行 `go run ./cmd/gen-plugins` 还原默认配置。

## 使用

1. 在 Agent Studio 的产物工具中显式启用 `save_excalidraw`。如果需要让 Agent 读取已有文件，再授权 `list_artifacts` 和 `get_artifact`。
2. 让 Agent 创建 `.excalidraw` 图表。也可通过普通产物登记工具首次上传该格式。打开会话中的本地产物或产物库，编辑完成后选择「保存版本」。
3. 同组聊天可以打开彼此的本地图表。网页保存时会在图表所属的会话中校验写权限并创建新版本。历史版本、固定版本、聊天附件、分享、引用和嵌入页面只读。嵌入页只能读取当前会话所列的版本。
4. 查看历史版本或 Agent 固定了同一文件的版本时，在原标签里切回最新版可继续编辑，草稿和撤销记录会保留。发生冲突时，可以先下载再加载新版。草稿不会持久化，关闭标签或离开页面前请保存或下载。

[装配入口](plugin.go) 通过 `artifact.writer` 注入写入能力，并按扩展名要求已有文件使用基础版本。普通工作区上传重试仍能取回已提交的回执。[编辑器](web/Diagram.vue) 按需加载 [React 画布](web/Canvas.tsx)。本地字体随该插件发布，不选插件的产品无需加载图表、React 或字体。

## 写入协议

[网页路由](routes/routes.go) 为 `PUT /api/conversations/:id/artifacts/excalidraw`。[工具](tools/tools.go) 由宿主绑定到当前会话和轮次。两者都要求场景的 `elements` 为数组，每项有非空的 `type` 字符串。可选的 `files` 以图片 ID 为键，每项的 `dataURL` 必须以 `data:image/` 开头。场景最大 8 MiB，仍受服务器文件大小和工具传输限制。

```json
{
  "name": "plan.excalidraw",
  "base_revision": 0,
  "scene": { "type": "excalidraw", "version": 2, "elements": [], "files": {} }
}
```

新建传 0，成功后返回 `artifact_id` 和 `revision`。更新传原文件名、原始 `artifact_id` 和编辑前的 `base_revision`。冲突时返回 `artifact_revision_conflict`，重新读取并合并，避免用新版本号直接重试。已有产物的发送和固定仍使用各自独立的工具权限。这里提供手动版本保存，暂不支持多人同步编辑和独立标注存储。
