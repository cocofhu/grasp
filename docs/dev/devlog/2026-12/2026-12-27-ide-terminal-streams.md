# 2026-12-27　浏览器 IDE 和内置终端按沙箱用途开流

- 日期　2026-12-27
- 范围　`plugins/http/handlers`、`plugins/sandbox/gateway`、`plugins/sandbox/manager`、`sandbox-gateway/{link,sandbox,gateway,scripts}`、`cmd/grasp` 和中英文帮助。
- 做了什么　删除 Server 的 IDE 回环监听。登录、HTTP 请求和 WebSocket 升级共用绑定了资源池、实例和启动代次的 IDE 拨号函数。内置 PTY 单独申请 Terminal 流，沿用 SSH 认证、主机密钥校验和窗口调整。重新进入时重新检查项目归属，连接关闭后释放该次会话。
- 为什么　上报的地址无法证明服务属于当前工作区。副本切换后，新连接必须经过当前连接持有者。已保存的文件应留在原工作区，断开的 Shell 需要重新打开。
- 如何验证　在 Linux 隔离网络中用临时 PostgreSQL、Redis 和测试对象存储运行 `sandbox-gateway/scripts/test-runner-registration.sh`。让两个 Runner 分别保存标记，核对 52×142、53×143 两组行列，轮流断开 WSS，交换接入和持有副本，验证另一侧仍可读写、重进后的文件和关闭后的流数。另用有头 Chromium 在本地测试页操作 code-server 和 xterm.js，检查中英文帮助。覆盖本地双副本和合成账号，未连接云厂商或生产环境。
