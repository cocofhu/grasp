# 2026-12-09（OpenAPI 与生成的前端类型按模块拆分）

- 日期：2026-12-09
- 范围：`server/openapi/`、`web/scripts/gen-openapi.mjs`、`web/src/lib/api/generated/`、`server/internal/router/routes_contract_test.go`、`.github/scripts/oasdiff.sh` 与 `test-oasdiff.py`、`.github/workflows/ci-web.yml`、`scripts/check.sh`、`.gitattributes`、文档
- 做了什么：
  - #1660。`server/openapi.yaml` 拆成 `server/openapi/document.yaml`（`openapi`、`info`、`servers`、`tags`）、`server/openapi/paths/<模块>.yaml`（29 个，按 operation 的 tag 归属）和 `server/openapi/components.yaml`（共享的 schema、响应、参数等）。按维护者决定不再提交合成后的 `openapi.yaml`。
  - 合成方式只有一种：`document.yaml`，`paths:` 下依次放各模块文件（按文件名排序、缩进两格），`components:` 下放 `components.yaml`。前端生成脚本、路由契约测试、`oasdiff.sh` 各自按这一规则拼接；`oasdiff.sh` 在基线仍是单文件时直接读取单文件。
  - 生成的前端类型按模块拆成 `generated/openapi/<模块>.d.ts`（该模块的 `paths` 与 `operations`）和 `generated/openapi/components.d.ts`；`generated/openapi.d.ts` 改为索引，`paths`、`operations` 继承各模块的接口，并保留 `additionalPaths`、`connectOperations`。导入路径不变，调用方无需修改。
  - 路由契约测试新增检查：`paths/<模块>.yaml` 中每个 operation 的 tag 必须是该模块；仓库中重新出现 `server/openapi.yaml` 时失败。
- 为什么：不同模块的接口改动落在不同文件，减少多人同时加接口时的冲突。
- 如何验证：合成结果与拆分前的 `openapi.yaml` 解析后完全相同（Python 与 Go 各比较一次）；新旧类型逐项比较键集合并双向可赋值（对照用例确认检查有效）；`npm run check:openapi`（含过期检测）、`npm run lint`、`vue-tsc --noEmit`、`npm run build`、API 客户端单测通过；路由契约测试、docguard、archguard 通过；`test-oasdiff.py` 15 个用例通过（新增拆分布局的不变与变更）；shellcheck 通过。
