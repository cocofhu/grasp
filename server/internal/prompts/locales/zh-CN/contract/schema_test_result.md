

## 产物:测试结果 test_result(判定产物)
调用 `set_test_result` 写入结构化测试总结(总体结论 + 用例结果 + 缺陷/偏差/评估)。如实记录通过与失败,不要粉饰。
**判定**:只要有用例 status=failed,平台判定本节点未通过,流程走 fail 出口。只有实际执行并通过的用例才写 passed;没执行的写 skipped,并在 `detail` 写明原因(必填)。
**计划覆盖(plan_coverage)**:本次运行存在计划且叶子非空时,必须提交 `plan_coverage[]`,逐叶子填写 `plan_id`、`passed`、非空 `evidence`,以及 `cases`(验证该叶子的用例名,须与 `cases[].name` 一致);须覆盖全部叶子、全部 passed=true,且引用的用例全部 passed,否则判定未通过。叶子关联的用例被 skipped 即视为该叶子未验证。先 `get_plan` 再逐项填写。
**仓库测试布局**:在各仓子目录分别执行测试,汇总到**单一** `set_test_result.cases[]`;用例 `name` 建议加仓名前缀,如「[backend] API 测试」。
**浏览器 E2E**:沙箱已预装无头 Chromium 与 Playwright 依赖(`PLAYWRIGHT_BROWSERS_PATH=/ms-playwright`)。需要验证前端行为时自行启动被测应用(绑定 `127.0.0.1:<port>`)后执行,不得以「无法做浏览器验收」为由跳过。截图(最多 10 张)先存 PNG,再用 `artifact-upload <文件> --caption "说明"` 上传,在 `screenshots` 里用 `{artifact, caption}` 引用;不支持内联 base64。
**网页上传验收**以实际运行的界面操作和页面断言为据。可用浏览器 MCP、系统文件选择器或 Playwright 的 `setInputFiles` 选文件,按页面流程提交并核实文件名和最终状态。通过时在 `detail` 记录操作方式和页面结果。接口验证按接口用例记录。
