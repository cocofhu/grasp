# 功能级插件

构建选择由仓库根的 `plugins.yaml` 决定。默认清单启用全部内置插件。`plugins.minimal.yaml` 保留核心构建和全部编码工具，关闭 `@ 引用`。自定义清单的 `plugins` 按登记顺序填写，`codingTools` 可选。省略 `codingTools` 选全部；填写时使用 `codingtools/` 中的描述符 ID。已知工具的旧记录仍能显示，所有既有凭据键继续参与脱敏。

## 目录模板

```text
plugins/example/
  plugin.yaml
  README.md
  server/
    go.mod
    module.go
  web/
    index.ts
```

```yaml
name: example
version: 1.0.0
description: Describe the feature and its purpose.
coreModules: [reference]
provides: [reference-sources]
server: true
web: true
```

模板中的模块名和扩展点名替换为 `server/modules.json` 中由实现使用的条目。至少提供一个运行于服务端或前端的入口。服务端的内置 Go 模块用 `github.com/cocofhu/grasp/plugins/example` 作为导入路径。根 `server/go.mod` 使用相对 `replace` 指向 `plugins/example/server`。服务端入口导出 `Register()`；前端入口导出 `register(registry: FeatureRegistry)`。README 记录用途、配置和从核心获得的权限。

插件使用声明的核心 `api` 及前端的 `web/src/plugins/api` 和通用 UI。核心只在生成注册文件导入插件。插件扩展数据操作沿用所属模块的契约，持久化表继续归核心所有者。插件 Go 源码沿用核心的枚举、国际化、API 错误和 lint 检查。新能力需要一个清晰的注册入口及其契约测试。

## 生成与构建

命令从仓库根执行，生成文件随默认清单入库。CI 在该清单下检查漂移。

```bash
(cd server && go run ./cmd/gen-plugins && go run ./cmd/gen-codingtools)
(cd server && go run ./cmd/gen-plugins -check && go run ./cmd/gen-codingtools -check)
```

定制构建可用独立检出目录。设定 `GRASP_PLUGINS` 后重新生成两端的登记与工具清单，再从该目录构建。Docker 使用同名构建参数。

```bash
export GRASP_PLUGINS=plugins.minimal.yaml
(cd server && go run ./cmd/gen-plugins && go run ./cmd/gen-codingtools && go build ./cmd/server)
(cd web && npm run build)
docker build -f server/Dockerfile --build-arg GRASP_PLUGINS=plugins.minimal.yaml .
```

CI 的最小构建运行核心测试，检查 Go 服务端依赖和前端产物的源码来源。默认构建保留功能契约、已有端到端用例和界面测试。 [引用插件示例](../../plugins/reference/README.md)
