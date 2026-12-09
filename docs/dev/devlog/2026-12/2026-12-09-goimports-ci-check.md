# 2026-12-09 Go import 分组与 goimports 门禁

- 日期：2026-12-09
- 范围：`server/`、`sandbox-gateway/` 中 58 个 Go 文件的 import 块，`.github/workflows/ci.yml` 的 `go-hygiene` 作业。
- 做了什么：用 `goimports` 把混在第三方分组里的标准库 import 单独分组。`identity/internal/authcore` 声明的包名是 `auth`，四个引用它的文件改为显式写 `auth` 别名，否则 `goimports` 会把它当作未使用的 import 删除。`go-hygiene` 在 `gofmt` 之后用固定版本 `golang.org/x/tools/cmd/goimports@v0.49.0` 检查三个 Go 模块的全部文件（含测试）。
- 为什么：GoLand 检查报告 342 处 import 未排序，`gofmt` 只在分组内排序，发现不了这类问题。检查没有放进 `.golangci.yml`，因为其中的 `_test\.go$` 路径排除同样作用于格式化器，会漏掉 47 个测试文件。
- 如何验证：改动行与原 import 行仅顺序和四个别名不同。四个 Go 模块 `go build`、`go vet` 通过（`server/e2e` 带 `e2ereal` 标签），受影响的 23 个服务端包和两个 Gateway 包测试通过，`golangci-lint` 四个模块 0 问题。把一个测试文件还原为改动前内容时，新步骤报告该文件。`actionlint`、`shellcheck` 通过。
