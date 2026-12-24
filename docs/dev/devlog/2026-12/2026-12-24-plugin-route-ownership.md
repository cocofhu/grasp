# 2026-12-24 插件路由、错误码与界面文案归属

- 日期为 2026-12-24。
- 范围包括 `cmd/gen-plugins`、`internal/buildmanifest`、`plugins/`、`web/src/`、`web/e2e/` 和 `sandbox-gateway/RUNNER.md`。

## 为什么

合并后的 Gin 路由表能检出缺失接口，却无法发现两个同时启用的插件挂错了接口。结构化产物仍有用户上传、预览和导出入口，原来的文案却随所有 Web 构建加载。未知模型的中文存储键还把统计数据和界面语言绑在了一起。

## 改动

- SSH 网关、嵌入票据和嵌入模型目录分别由 Sandbox、Identity 和 Agent 挂载。按插件独立挂载检查每条路由是否由该插件声明。Web 与 Page Harness 自行声明静态路径和 OpenAPI 标签。插件清单禁止从根 `internal/` 声明共享包和表。
- 产物、GitHub 引用、桌面操作、沙箱服务和定价错误码跟随处理方。HTTP 与 Web 使用重新生成的错误标识。迁移清单保留原有错误码字符串。工作区缺少服务时返回通用 503，引用下载找不到绑定时使用引用错误，实际打开文件失败时由产物服务分类。未选用引用插件时的拒绝仍由会话层提供。工作树目录与分支由 Projects 校验，密钥掩码、内存限制和显示名由 Identity 的安装设置校验，避免为错误常量反向引入插件。
- 移除四个无调用的 API 错误码和五个无调用的服务端翻译键。会话的 `modelNotice` 会按错误码查找切换失败的提示，保留会话插件的 `model_switch_failed` 双语文案和注册项。四个沙箱错误由 `APIError` 从翻译键生成，改用 `WithCode` 显式绑定，覆盖恢复失败、服务未就绪和忙时销毁。
- 保留九种结构化预览。产物、模型路由与推理强度、拖放引用和会话通知使用各自插件的词典。两个浏览器测试页面直接构造问题和表单。清理过期接口前缀、旧存储键、未使用的文案和配置包装函数。
- 全新库将未归属的用量记在 `__unknown__`。未设置别名时 API 返回空显示名，客户端按当前语言显示。已有自定义名称保留原文。

## 验证

- 用 `go test ./...` 检查路由、错误码、翻译、模块依赖与表结构。分别执行 `scripts/build-profile.py` 的 `minimal` 和 `web-without-artifact` 构建，检查物理裁剪后的注册表和依赖。
- 在 `web/` 运行 `npm run lint`、`npm run build` 及插件、用量、产物预览和拖放测试。产品测试在中英文下分别断言已选择插件的专用文案存在且未选插件的文案缺席。
- 运行 `go vet ./...`、golangci-lint 和 `scripts/cover-check-server.sh 90`，服务端核心覆盖率为 91.2%。完整前端测试通过 3,307 项，跳过 3 项。29 个 Chromium 用例通过，覆盖预检表单、问题布局、友好文件名、沙箱面板和未知模型的显示名。
- 在 `web-without-artifact-with-reference` 移除产物源码后运行 `TestCompiledReferenceEndpointsWithoutServices`，验证引用下载在服务缺席时仍返回 503。
- 将 Web 和 Page Harness 的装配依赖登记在根 `architecture.json`，供 Go 和覆盖率脚本共同读取。两个新模块的注册代码覆盖率均为 100%，按仓库规则设定 99% 的覆盖率下限。
