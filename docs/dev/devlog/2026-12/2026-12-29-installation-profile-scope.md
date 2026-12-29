# 2026-12-29 安装资料写入和错误处理

- 日期为 2026-12-29。
- 范围为 `plugins/identity/installation`、`plugins/identity/architecture.json` 和 `plugins/http/handlers`。
- 将安装模块说明和源码文件名对齐当前资料与设置职责。保留两个旧的公开变量错误并标记弃用，错误码和双语目录不变。
- 旧测试直接构造共享变量错误，无法验证资料写入会产生的错误。新用例经 HTTP 更新名称和模型显示名，核对错误码、更新失败后的原值及缺失安装记录的响应。
- 可用 `go test ./plugins/identity/installation/... ./plugins/http/handlers -run 'Test.*Installation'` 验证。
