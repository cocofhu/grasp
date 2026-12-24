# 2026-12-24 保留预览页模型目录读取失败的原因

- 日期 2026-12-24
- 范围 `plugins/http/handlers/preview_model.go` 和 `preview_model_site_test.go`
- 做了什么　预览页读取 Agent 或模型配置失败时，将原始错误交给现有请求日志处理。对外沿用 HTTP 503 和 `model_catalog_unavailable`。
- 为什么　Agent 目录改用 `Lookup` 后由调用方处理读取错误。只看查询是否命中，会让维护人员无法区分缺少 Agent 和目录快照读取失败。
- 如何验证　运行 `go test ./plugins/http/handlers -run '^TestPreviewModelCatalog'`。让目录读取返回测试错误，检查请求诊断保留了原始错误，响应中没有内部错误文本。同时验证正常站点仍返回各自的模型。
