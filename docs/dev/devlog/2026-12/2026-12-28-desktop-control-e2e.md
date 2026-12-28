# 2026-12-28 桌面接管发布测试

- 范围为 `sandbox-gateway/scripts/test-desktop-e2e.sh` 和 #1970 的变更记录合并。
- [RC1 桌面发布](https://github.com/cocofhu/grasp/actions/runs/52287711506/job/161703269017) 收到了正确的英文拒绝原因。原脚本只识别中文，导致发布在推送前停止。
- 解析 MCP 的 JSON 回执并核对真实指针位置。用户接管时点击必须被拒绝、附带原因、指针保持不变，截图仍须返回图像数据。交还后再次发送相同点击，验证成功回执和指针的目标坐标。具体拒绝原因由 `TestMCPSoftInterlock` 对照运行时文案验证。
- 回放 RC1 的拒绝回执并验证异常样本。在独立 Xvfb 中使用实际桌面控制接口和 `grasp-desktop mcp` 连跑五次。桌面、控制接口、文案及命令行单测、干净容器中的桌面会话测试、启动探测与 ShellCheck 均通过。
